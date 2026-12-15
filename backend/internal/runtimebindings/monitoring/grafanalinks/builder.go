package grafanalinks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	identitysecurefile "github.com/domainry/praxis-identity-sdk/securefile"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

const (
	maximumRegistryBytes  = 1 << 20
	maximumTenantProfiles = 4096
	maximumLinkBytes      = 8 << 10
	maximumWindow         = 6 * time.Hour
	minimumWindow         = time.Minute
)

var (
	tenantIDPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	datasourceUIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,40}$`)
)

type Config struct {
	Development  bool
	RegistryFile string
}

type registryDocument struct {
	MaximumWindowSeconds int64           `json:"maximum_window_seconds"`
	Tenants              []tenantProfile `json:"tenants"`
}

type tenantProfile struct {
	TenantID           string `json:"tenant_id"`
	PublicBaseURL      string `json:"public_base_url"`
	OrganizationID     int64  `json:"organization_id"`
	TempoDatasourceUID string `json:"tempo_datasource_uid"`
	LokiDatasourceUID  string `json:"loki_datasource_uid"`
}

type profile struct {
	baseURL            *url.URL
	organizationID     int64
	tempoDatasourceUID string
	lokiDatasourceUID  string
}

type Builder struct {
	maximumWindow time.Duration
	profiles      map[string]profile
}

func ConfigFromEnvironment(development bool) Config {
	return Config{Development: development, RegistryFile: strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_GRAFANA_REGISTRY_FILE"))}
}

func Open(config Config) (*Builder, error) {
	if config.RegistryFile == "" {
		return &Builder{maximumWindow: maximumWindow}, nil
	}
	payload, err := identitysecurefile.Read(config.RegistryFile, identitysecurefile.Policy{
		Label: "Praxis Monitoring Grafana registry", Maximum: maximumRegistryBytes, Private: true,
	})
	if err != nil {
		return nil, errors.New("read Grafana tenant registry")
	}
	defer clear(payload)
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var document registryDocument
	if err = decoder.Decode(&document); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) ||
		len(document.Tenants) == 0 || len(document.Tenants) > maximumTenantProfiles {
		return nil, errors.New("Grafana tenant registry is invalid")
	}
	window := time.Duration(document.MaximumWindowSeconds) * time.Second
	if window < minimumWindow || window > maximumWindow {
		return nil, errors.New("Grafana maximum time window is invalid")
	}
	profiles := make(map[string]profile, len(document.Tenants))
	for _, configured := range document.Tenants {
		if !tenantIDPattern.MatchString(configured.TenantID) || configured.OrganizationID < 1 ||
			!datasourceUIDPattern.MatchString(configured.TempoDatasourceUID) ||
			!datasourceUIDPattern.MatchString(configured.LokiDatasourceUID) {
			return nil, errors.New("Grafana tenant profile is invalid")
		}
		if _, duplicate := profiles[configured.TenantID]; duplicate {
			return nil, errors.New("Grafana tenant profile is duplicated")
		}
		baseURL, parseErr := validatePublicBaseURL(configured.PublicBaseURL, config.Development)
		if parseErr != nil {
			return nil, parseErr
		}
		profiles[configured.TenantID] = profile{
			baseURL: baseURL, organizationID: configured.OrganizationID,
			tempoDatasourceUID: configured.TempoDatasourceUID, lokiDatasourceUID: configured.LokiDatasourceUID,
		}
	}
	return &Builder{maximumWindow: window, profiles: profiles}, nil
}

func (builder *Builder) Configured(tenantID string) bool {
	_, exists := builder.profiles[tenantID]
	return exists
}

func (builder *Builder) Build(_ context.Context, tenantID string, request domain.ExpertLinkRequest, now time.Time) (domain.ExpertLink, error) {
	if builder == nil || !tenantIDPattern.MatchString(tenantID) || request.Validate() != nil || now.IsZero() {
		return domain.ExpertLink{}, domain.ErrInvalidExpertLink
	}
	configured, exists := builder.profiles[tenantID]
	if !exists {
		return domain.ExpertLink{}, domain.ErrNotConfigured
	}
	startsAt, endsAt := request.StartsAt.UTC(), request.EndsAt.UTC()
	if endsAt.Sub(startsAt) > builder.maximumWindow || endsAt.After(now.UTC().Add(5*time.Minute)) {
		return domain.ExpertLink{}, domain.ErrInvalidExpertLink
	}
	panes, err := buildPanes(configured, request, startsAt, endsAt)
	if err != nil {
		return domain.ExpertLink{}, domain.ErrUnavailable
	}
	target := *configured.baseURL
	target.Path = strings.TrimRight(target.Path, "/") + "/explore"
	query := url.Values{}
	query.Set("panes", string(panes))
	query.Set("schemaVersion", "1")
	query.Set("orgId", strconv.FormatInt(configured.organizationID, 10))
	target.RawQuery = query.Encode()
	if value := target.String(); len(value) <= maximumLinkBytes {
		return domain.ExpertLink{Kind: request.Kind, URL: value, StartsAt: startsAt, EndsAt: endsAt, GeneratedAt: now.UTC()}, nil
	}
	return domain.ExpertLink{}, domain.ErrUnavailable
}

type paneDocument map[string]pane

type pane struct {
	Datasource string    `json:"datasource"`
	Queries    []query   `json:"queries"`
	Range      paneRange `json:"range"`
}

type paneRange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

type query struct {
	RefID      string     `json:"refId"`
	Datasource datasource `json:"datasource"`
	QueryType  string     `json:"queryType"`
	Query      string     `json:"query,omitempty"`
	Expression string     `json:"expr,omitempty"`
	EditorMode string     `json:"editorMode,omitempty"`
	Limit      int        `json:"limit,omitempty"`
}

type datasource struct {
	Type string `json:"type"`
	UID  string `json:"uid"`
}

func buildPanes(configured profile, request domain.ExpertLinkRequest, startsAt, endsAt time.Time) ([]byte, error) {
	value := pane{Range: paneRange{From: strconv.FormatInt(startsAt.UnixMilli(), 10), To: strconv.FormatInt(endsAt.UnixMilli(), 10)}}
	switch request.Kind {
	case domain.ExpertLinkTrace:
		value.Datasource = configured.tempoDatasourceUID
		queryValue := request.TraceID
		if queryValue == "" {
			queryValue = `{ resource.service.name = ` + strconv.Quote(request.Service) + ` }`
		}
		value.Queries = []query{{
			RefID: "A", Datasource: datasource{Type: "tempo", UID: configured.tempoDatasourceUID},
			QueryType: "traceql", Query: queryValue, Limit: 20,
		}}
	case domain.ExpertLinkLogs:
		value.Datasource = configured.lokiDatasourceUID
		expression := `{service_name=` + strconv.Quote(request.Service) + `} | json`
		if request.TraceID != "" {
			expression += ` | trace_id=` + strconv.Quote(request.TraceID)
		}
		value.Queries = []query{{
			RefID: "A", Datasource: datasource{Type: "loki", UID: configured.lokiDatasourceUID},
			QueryType: "range", Expression: expression, EditorMode: "code",
		}}
	default:
		return nil, domain.ErrInvalidExpertLink
	}
	return json.Marshal(paneDocument{"monitoring": value})
}

func validatePublicBaseURL(raw string, development bool) (*url.URL, error) {
	value, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" {
		return nil, errors.New("Grafana public base URL is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(value.Hostname(), "."))
	loopback := host == "localhost" || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
	if value.Scheme != "https" && !(development && value.Scheme == "http" && loopback) || host == "" || value.Host != strings.ToLower(value.Host) {
		return nil, errors.New("Grafana public base URL is unsafe")
	}
	rawPath := strings.TrimSpace(value.Path)
	cleaned := path.Clean("/" + strings.TrimPrefix(rawPath, "/"))
	if cleaned == "/." || rawPath != "" && cleaned != "/"+strings.Trim(strings.TrimPrefix(rawPath, "/"), "/") {
		return nil, errors.New("Grafana public base path is invalid")
	}
	if cleaned == "/" {
		cleaned = ""
	}
	value.Scheme, value.Path = strings.ToLower(value.Scheme), cleaned
	return value, nil
}
