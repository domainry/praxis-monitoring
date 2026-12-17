package prometheuspipeline

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	identitysecurefile "github.com/domainry/praxis-identity-sdk/securefile"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/netpolicy"
)

const (
	maximumRegistryBytes  = 1 << 20
	maximumTenantProfiles = 4096
	maximumResponseBytes  = 256 << 10
	maximumSeries         = 16
	defaultFreshness      = 90 * time.Second
)

var (
	tenantIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	stableKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
)

type Config struct {
	Development        bool
	RegistryFile       string
	SharedEndpoint     string
	SharedAudience     string
	SharedNetworkScope string
	Timeout            time.Duration
}

type registryDocument struct {
	FreshnessSeconds int64           `json:"freshness_seconds"`
	Tenants          []tenantProfile `json:"tenants"`
}

type tenantProfile struct {
	TenantID     string    `json:"tenant_id"`
	Endpoint     string    `json:"endpoint"`
	Audience     string    `json:"audience"`
	NetworkScope string    `json:"network_scope"`
	Jobs         jobConfig `json:"jobs"`
}

type jobConfig struct {
	Prometheus   string `json:"prometheus"`
	Alertmanager string `json:"alertmanager"`
	Collector    string `json:"collector"`
	Tempo        string `json:"tempo"`
	Loki         string `json:"loki"`
	Grafana      string `json:"grafana"`
}

type profile struct {
	endpoint   *url.URL
	audience   string
	jobs       map[string]string
	httpClient *http.Client
	nativeMT   bool
}

type TokenIssuer interface {
	Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error)
}

type Client struct {
	profiles          map[string]profile
	shared            *profile
	issuer            TokenIssuer
	freshness         time.Duration
	lastAttemptAtMS   atomic.Int64
	lastSuccessAtMS   atomic.Int64
	lastAttemptFailed atomic.Bool
}

type Stats struct {
	ConfiguredProfiles int
	LastAttemptAt      time.Time
	LastSuccessAt      time.Time
	LastAttemptFailed  bool
}

func ConfigFromEnvironment(development bool) Config {
	return Config{
		Development:        development,
		RegistryFile:       strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_PROMETHEUS_REGISTRY_FILE")),
		SharedEndpoint:     strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_PROMETHEUS_SHARED_ENDPOINT")),
		SharedAudience:     strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_PROMETHEUS_SHARED_AUDIENCE")),
		SharedNetworkScope: strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_PROMETHEUS_SHARED_NETWORK_SCOPE")),
		Timeout:            8 * time.Second,
	}
}

func defaultPipelineJobs() map[string]string {
	return map[string]string{
		"prometheus":   "prometheus",
		"alertmanager": "alertmanager",
		"collector":    "otel-collector",
		"tempo":        "tempo",
		"loki":         "loki",
		"grafana":      "grafana",
	}
}

func Open(config Config, issuer TokenIssuer) (*Client, error) {
	timeout := config.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 8 * time.Second
	}
	if config.SharedEndpoint != "" {
		scope := strings.TrimSpace(config.SharedNetworkScope)
		if scope == "" {
			if config.Development {
				scope = "loopback_development"
			} else {
				scope = "private_service"
			}
		}
		endpoint, parseErr := validateEndpoint(config.SharedEndpoint, config.Development, scope)
		if parseErr != nil {
			return nil, parseErr
		}
		audience := strings.TrimSpace(config.SharedAudience)
		if audience != "" && !stableKeyPattern.MatchString(audience) {
			return nil, errors.New("Prometheus shared audience is invalid")
		}
		if audience != "" && issuer == nil {
			return nil, errors.New("Prometheus service identity is required")
		}
		httpClient, clientErr := directHTTPClient(endpoint, timeout, config.Development, scope)
		if clientErr != nil {
			return nil, clientErr
		}
		sharedProfile := &profile{
			endpoint:   endpoint,
			audience:   audience,
			jobs:       defaultPipelineJobs(),
			httpClient: httpClient,
			nativeMT:   true,
		}
		return &Client{profiles: map[string]profile{}, shared: sharedProfile, issuer: issuer, freshness: defaultFreshness}, nil
	}
	if config.RegistryFile == "" {
		return &Client{profiles: map[string]profile{}, issuer: issuer, freshness: defaultFreshness}, nil
	}
	if issuer == nil {
		return nil, errors.New("Prometheus service identity is required")
	}
	payload, err := identitysecurefile.Read(config.RegistryFile, identitysecurefile.Policy{
		Label: "Praxis Monitoring Prometheus registry", Maximum: maximumRegistryBytes, Private: true,
	})
	if err != nil {
		return nil, errors.New("read Prometheus tenant registry")
	}
	defer clear(payload)
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var document registryDocument
	if err = decoder.Decode(&document); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) ||
		len(document.Tenants) == 0 || len(document.Tenants) > maximumTenantProfiles {
		return nil, errors.New("Prometheus tenant registry is invalid")
	}
	freshness := time.Duration(document.FreshnessSeconds) * time.Second
	if freshness < 30*time.Second || freshness > 5*time.Minute {
		return nil, errors.New("Prometheus pipeline freshness is invalid")
	}
	profiles := make(map[string]profile, len(document.Tenants))
	for _, configured := range document.Tenants {
		configured.TenantID = strings.TrimSpace(configured.TenantID)
		configured.Audience = strings.TrimSpace(configured.Audience)
		configured.NetworkScope = strings.TrimSpace(configured.NetworkScope)
		jobs, jobsErr := configured.Jobs.validate()
		if !tenantIDPattern.MatchString(configured.TenantID) || (configured.Audience != "" && !stableKeyPattern.MatchString(configured.Audience)) ||
			configured.NetworkScope != "public" && configured.NetworkScope != "private_service" && configured.NetworkScope != "loopback_development" || jobsErr != nil {
			return nil, errors.New("Prometheus tenant profile is invalid")
		}
		if _, duplicate := profiles[configured.TenantID]; duplicate {
			return nil, errors.New("Prometheus tenant profile is duplicated")
		}
		endpoint, parseErr := validateEndpoint(configured.Endpoint, config.Development, configured.NetworkScope)
		if parseErr != nil {
			return nil, parseErr
		}
		if configured.Audience == "" && !(config.Development && configured.NetworkScope == "loopback_development") {
			return nil, errors.New("Prometheus production profile requires service identity")
		}
		httpClient, clientErr := directHTTPClient(endpoint, timeout, config.Development, configured.NetworkScope)
		if clientErr != nil {
			return nil, clientErr
		}
		profiles[configured.TenantID] = profile{endpoint: endpoint, audience: configured.Audience, jobs: jobs, httpClient: httpClient}
	}
	return &Client{profiles: profiles, issuer: issuer, freshness: freshness}, nil
}

func (client *Client) Read(ctx context.Context, tenantID string, now time.Time) (result domain.PipelineSnapshot, resultErr error) {
	if client == nil || ctx == nil || !tenantIDPattern.MatchString(tenantID) || now.IsZero() {
		return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
	}
	defer func() { client.recordAttempt(resultErr) }()
	configured, exists := client.profiles[tenantID]
	if !exists {
		if client.shared != nil {
			configured = *client.shared
		} else {
			return domain.PipelineSnapshot{}, domain.ErrPipelineNotConfigured
		}
	}
	form := url.Values{}
	form.Set("query", pipelineQuery(configured.jobs, client.freshness))
	form.Set("time", strconv.FormatInt(now.UTC().Unix(), 10))
	form.Set("timeout", "5s")
	form.Set("limit", strconv.Itoa(maximumSeries))
	payload, err := client.query(ctx, tenantID, configured, "/api/v1/query", form)
	if err != nil {
		return domain.PipelineSnapshot{}, err
	}
	defer clear(payload)
	snapshot, parseErr := parseResponse(payload, configured.jobs, client.freshness, now.UTC())
	if parseErr != nil {
		return domain.PipelineSnapshot{}, parseErr
	}
	lastSuccess := now.UTC()
	if prev := client.lastSuccessAtMS.Load(); prev > 0 && time.UnixMilli(prev).UTC().After(lastSuccess) {
		lastSuccess = time.UnixMilli(prev).UTC()
	}
	snapshot.RefreshFreshnessMetadata("prometheus", lastSuccess)
	return snapshot, nil
}

func (client *Client) Stats() Stats {
	if client == nil {
		return Stats{}
	}
	value := Stats{ConfiguredProfiles: len(client.profiles), LastAttemptFailed: client.lastAttemptFailed.Load()}
	if milliseconds := client.lastAttemptAtMS.Load(); milliseconds > 0 {
		value.LastAttemptAt = time.UnixMilli(milliseconds).UTC()
	}
	if milliseconds := client.lastSuccessAtMS.Load(); milliseconds > 0 {
		value.LastSuccessAt = time.UnixMilli(milliseconds).UTC()
	}
	return value
}

func (client *Client) recordAttempt(err error) {
	now := time.Now().UTC().UnixMilli()
	client.lastAttemptAtMS.Store(now)
	client.lastAttemptFailed.Store(err != nil)
	if err == nil {
		client.lastSuccessAtMS.Store(now)
	}
}

type responseEnvelope struct {
	Status   string       `json:"status"`
	Data     responseData `json:"data"`
	Warnings []string     `json:"warnings,omitempty"`
	Infos    []string     `json:"infos,omitempty"`
}

type responseData struct {
	ResultType string         `json:"resultType"`
	Result     []responseItem `json:"result"`
}

type responseItem struct {
	Metric map[string]string `json:"metric"`
	Value  []json.RawMessage `json:"value"`
}

func parseResponse(payload []byte, jobs map[string]string, freshness time.Duration, now time.Time) (domain.PipelineSnapshot, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var envelope responseEnvelope
	if err := decoder.Decode(&envelope); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) ||
		envelope.Status != "success" || envelope.Data.ResultType != "vector" || len(envelope.Data.Result) > maximumSeries || len(envelope.Warnings) > 0 || len(envelope.Infos) > 0 {
		return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
	}
	byJob := make(map[string]domain.PipelineComponent, len(envelope.Data.Result))
	for _, item := range envelope.Data.Result {
		if len(item.Metric) != 1 || item.Metric["job"] == "" || len(item.Value) != 2 {
			return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
		}
		job := item.Metric["job"]
		if _, duplicate := byJob[job]; duplicate {
			return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
		}
		var timestamp float64
		var sample string
		if json.Unmarshal(item.Value[0], &timestamp) != nil || json.Unmarshal(item.Value[1], &sample) != nil || math.IsNaN(timestamp) || math.IsInf(timestamp, 0) || timestamp <= 0 || sample != "0" && sample != "1" {
			return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
		}
		observedAt := time.UnixMilli(int64(timestamp * 1000)).UTC()
		state := domain.PipelineComponentUnavailable
		if sample == "1" {
			state = domain.PipelineComponentHealthy
		}
		if observedAt.After(now.Add(5*time.Minute)) || now.Sub(observedAt) > freshness {
			state = domain.PipelineComponentUnknown
			observedAt = time.Time{}
		}
		byJob[job] = domain.PipelineComponent{State: state, ObservedAt: observedAt}
	}
	result := domain.EmptyPipeline(domain.PipelineAvailable, now)
	for index := range result.Components {
		if component, found := byJob[jobs[result.Components[index].Key]]; found {
			component.Key = result.Components[index].Key
			result.Components[index] = component
		}
	}
	result.RefreshFreshnessMetadata("prometheus", now.UTC())
	if result.Validate() != nil {
		return domain.PipelineSnapshot{}, domain.ErrPipelineUnavailable
	}
	return result, nil
}

func (value jobConfig) validate() (map[string]string, error) {
	result := map[string]string{
		"prometheus": strings.TrimSpace(value.Prometheus), "alertmanager": strings.TrimSpace(value.Alertmanager),
		"collector": strings.TrimSpace(value.Collector), "tempo": strings.TrimSpace(value.Tempo),
		"loki": strings.TrimSpace(value.Loki), "grafana": strings.TrimSpace(value.Grafana),
	}
	seen := make(map[string]struct{}, len(result))
	for _, job := range result {
		if !stableKeyPattern.MatchString(job) {
			return nil, errors.New("Prometheus pipeline job is invalid")
		}
		if _, duplicate := seen[job]; duplicate {
			return nil, errors.New("Prometheus pipeline job is duplicated")
		}
		seen[job] = struct{}{}
	}
	return result, nil
}

func pipelineQuery(jobs map[string]string, freshness time.Duration) string {
	values := make([]string, 0, len(jobs))
	for _, job := range jobs {
		values = append(values, regexp.QuoteMeta(job))
	}
	sort.Strings(values)
	series := `up{job=~"` + strings.Join(values, "|") + `"}`
	// A Prometheus instant result carries evaluation time, not scrape time.
	// Keep the job unknown when any of its last scrapes are too old.
	return `min by (job) (` + series + `) and on (job) (min by (job) (timestamp(` + series + `)) >= (time() - ` + strconv.FormatInt(int64(freshness/time.Second), 10) + `))`
}

func jsonContentType(value string) bool {
	value = strings.ToLower(strings.TrimSpace(strings.SplitN(value, ";", 2)[0]))
	return value == "application/json"
}

func validateEndpoint(raw string, development bool, networkScope string) (*url.URL, error) {
	value, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" {
		return nil, errors.New("Prometheus endpoint is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(value.Hostname(), "."))
	loopback := host == "localhost" || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
	if value.Scheme != "https" && !(development && value.Scheme == "http" && networkScope == "loopback_development" && loopback) || host == "" || value.Host != strings.ToLower(value.Host) {
		return nil, errors.New("Prometheus endpoint transport is unsafe")
	}
	if networkScope == "loopback_development" && (!development || !loopback) || loopback && networkScope != "loopback_development" {
		return nil, errors.New("loopback Prometheus requires development mode")
	}
	rawPath := strings.TrimSpace(value.Path)
	cleaned := path.Clean("/" + strings.TrimPrefix(rawPath, "/"))
	if cleaned == "/." || rawPath != "" && cleaned != "/"+strings.Trim(strings.TrimPrefix(rawPath, "/"), "/") {
		return nil, errors.New("Prometheus endpoint path is invalid")
	}
	if cleaned == "/" {
		cleaned = ""
	}
	value.Scheme, value.Path = strings.ToLower(value.Scheme), cleaned
	return value, nil
}

func directHTTPClient(endpoint *url.URL, timeout time.Duration, development bool, networkScope string) (*http.Client, error) {
	host := endpoint.Hostname()
	port := endpoint.Port()
	if port == "" {
		if endpoint.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			addressHost, addressPort, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(strings.TrimSuffix(addressHost, "."), host) || addressPort != port {
				return nil, errors.New("Prometheus destination changed")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, errors.New("resolve Prometheus endpoint")
			}
			for _, address := range addresses {
				resolved := address.Unmap()
				if !allowedAddress(resolved, development, networkScope) {
					continue
				}
				connection, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.String(), port))
				if dialErr == nil {
					return connection, nil
				}
			}
			return nil, errors.New("Prometheus endpoint has no allowed address")
		},
		ForceAttemptHTTP2: true, MaxConnsPerHost: 16, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: timeout, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func allowedAddress(address netip.Addr, development bool, networkScope string) bool {
	address = address.Unmap()
	if netpolicy.IsAlwaysForbidden(address) {
		return false
	}
	if address.IsLoopback() {
		return development && networkScope == "loopback_development"
	}
	if address.IsPrivate() {
		return networkScope == "private_service"
	}
	return networkScope == "public"
}

func (client *Client) query(ctx context.Context, tenantID string, configured profile, suffix string, form url.Values) ([]byte, error) {
	target := *configured.endpoint
	target.Path = strings.TrimRight(target.Path, "/") + suffix
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return nil, domain.ErrPipelineUnavailable
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if configured.nativeMT {
		request.Header.Set("X-Scope-OrgID", tenantID)
	}
	if configured.audience != "" {
		token, tokenErr := client.issuer.Token(ctx, tenantID, configured.audience, []serviceidentity.Grant{{Resource: "monitoring.pipeline", Action: "read"}})
		if tokenErr != nil {
			return nil, domain.ErrPipelineUnavailable
		}
		request.Header.Set("Authorization", "Bearer "+token.Bearer())
	}
	response, err := configured.httpClient.Do(request)
	if err != nil {
		return nil, domain.ErrPipelineUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !jsonContentType(response.Header.Get("Content-Type")) || response.ContentLength > maximumResponseBytes {
		return nil, domain.ErrPipelineUnavailable
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, maximumResponseBytes+1))
	if err != nil || len(payload) > maximumResponseBytes {
		return nil, domain.ErrPipelineUnavailable
	}
	return payload, nil
}
