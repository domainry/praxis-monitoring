package alertmanager

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	identitysecurefile "github.com/domainry/praxis-identity-sdk/securefile"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	operatordomain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/netpolicy"
)

const (
	maximumRegistryBytes  = 1 << 20
	maximumTenantProfiles = 4096
	maximumResponseBytes  = 2 << 20
	maximumAlerts         = 2048
	maximumLabels         = 64
)

var (
	tenantIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	stableKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]*(?:\.[a-z][a-z0-9_-]*)*$`)
	silenceIDPattern = regexp.MustCompile(`^[A-Fa-f0-9]{8}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{4}-[A-Fa-f0-9]{12}$`)
)

type Config struct {
	Development  bool
	RegistryFile string
	Timeout      time.Duration
}

type registryDocument struct {
	Tenants []tenantProfile `json:"tenants"`
}

type tenantProfile struct {
	TenantID     string `json:"tenant_id"`
	Endpoint     string `json:"endpoint"`
	Audience     string `json:"audience"`
	NetworkScope string `json:"network_scope"`
}

type profile struct {
	endpoint   *url.URL
	audience   string
	httpClient *http.Client
}

type TokenIssuer interface {
	Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error)
}

type Client struct {
	profiles          map[string]profile
	issuer            TokenIssuer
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
		Development:  development,
		RegistryFile: strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_ALERTMANAGER_REGISTRY_FILE")),
		Timeout:      8 * time.Second,
	}
}

func Open(config Config, issuer TokenIssuer) (*Client, error) {
	timeout := config.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 8 * time.Second
	}
	if config.RegistryFile == "" {
		return &Client{profiles: map[string]profile{}, issuer: issuer}, nil
	}
	if issuer == nil {
		return nil, errors.New("Alertmanager service identity is required")
	}
	payload, err := identitysecurefile.Read(config.RegistryFile, identitysecurefile.Policy{
		Label: "Praxis Monitoring Alertmanager registry", Maximum: maximumRegistryBytes, Private: true,
	})
	if err != nil {
		return nil, errors.New("read Alertmanager tenant registry")
	}
	defer clear(payload)
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var document registryDocument
	if err = decoder.Decode(&document); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) ||
		len(document.Tenants) == 0 || len(document.Tenants) > maximumTenantProfiles {
		return nil, errors.New("Alertmanager tenant registry is invalid")
	}
	profiles := make(map[string]profile, len(document.Tenants))
	for _, configured := range document.Tenants {
		configured.TenantID = strings.TrimSpace(configured.TenantID)
		configured.Audience = strings.TrimSpace(configured.Audience)
		configured.NetworkScope = strings.TrimSpace(configured.NetworkScope)
		if !tenantIDPattern.MatchString(configured.TenantID) ||
			(configured.Audience != "" && !stableKeyPattern.MatchString(configured.Audience)) ||
			configured.NetworkScope != "public" && configured.NetworkScope != "private_service" && configured.NetworkScope != "loopback_development" {
			return nil, errors.New("Alertmanager tenant profile is invalid")
		}
		if _, duplicate := profiles[configured.TenantID]; duplicate {
			return nil, errors.New("Alertmanager tenant profile is duplicated")
		}
		endpoint, parseErr := validateEndpoint(configured.Endpoint, config.Development, configured.NetworkScope)
		if parseErr != nil {
			return nil, parseErr
		}
		if configured.Audience == "" && !(config.Development && configured.NetworkScope == "loopback_development") {
			return nil, errors.New("Alertmanager production profile requires service identity")
		}
		httpClient, clientErr := directHTTPClient(endpoint, timeout, config.Development, configured.NetworkScope)
		if clientErr != nil {
			return nil, clientErr
		}
		profiles[configured.TenantID] = profile{endpoint: endpoint, audience: configured.Audience, httpClient: httpClient}
	}
	return &Client{profiles: profiles, issuer: issuer}, nil
}

func (client *Client) ListActive(ctx context.Context, tenantID string) (result []domain.ActiveAlert, resultErr error) {
	if client == nil || ctx == nil || !tenantIDPattern.MatchString(tenantID) {
		return nil, domain.ErrAlertSourceUnavailable
	}
	defer func() { client.recordAttempt(resultErr) }()
	configured, exists := client.profiles[tenantID]
	if !exists {
		return nil, domain.ErrAlertSourceNotConfigured
	}
	target := *configured.endpoint
	target.Path = strings.TrimRight(target.Path, "/") + "/api/v2/alerts"
	query := url.Values{}
	query.Set("active", "true")
	query.Set("silenced", "true")
	query.Set("inhibited", "true")
	query.Set("unprocessed", "true")
	target.RawQuery = query.Encode()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, domain.ErrAlertSourceUnavailable
	}
	request.Header.Set("Accept", "application/json")
	if configured.audience != "" {
		token, tokenErr := client.issuer.Token(ctx, tenantID, configured.audience, []serviceidentity.Grant{{Resource: "monitoring.alerts", Action: "read"}})
		if tokenErr != nil {
			return nil, domain.ErrAlertSourceUnavailable
		}
		request.Header.Set("Authorization", "Bearer "+token.Bearer())
	}
	response, err := configured.httpClient.Do(request)
	if err != nil {
		return nil, domain.ErrAlertSourceUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !jsonContentType(response.Header.Get("Content-Type")) || response.ContentLength > maximumResponseBytes {
		return nil, domain.ErrAlertSourceUnavailable
	}
	reader := io.LimitReader(response.Body, maximumResponseBytes+1)
	payload, err := io.ReadAll(reader)
	if err != nil || len(payload) > maximumResponseBytes {
		return nil, domain.ErrAlertSourceUnavailable
	}
	defer clear(payload)
	return parseAlerts(payload)
}

func (client *Client) IsActiveOccurrence(ctx context.Context, tenantID, fingerprint string, startsAt time.Time) (bool, error) {
	if !domain.IsAlertFingerprint(fingerprint) || startsAt.IsZero() {
		return false, domain.ErrAlertSourceUnavailable
	}
	alerts, err := client.ListActive(ctx, tenantID)
	if err != nil {
		return false, err
	}
	for _, alert := range alerts {
		if alert.Fingerprint == fingerprint && alert.StartsAt.Equal(startsAt) {
			return true, nil
		}
	}
	return false, nil
}

func (client *Client) EnsureSilence(ctx context.Context, tenantID string, window operatordomain.MaintenanceWindow) (result string, resultErr error) {
	if client == nil || ctx == nil || window.Validate() != nil || tenantID != window.TenantID {
		return "", domain.ErrAlertSourceUnavailable
	}
	defer func() { client.recordAttempt(resultErr) }()
	configured, exists := client.profiles[tenantID]
	if !exists {
		return "", domain.ErrAlertSourceNotConfigured
	}
	silences, err := client.listSilences(ctx, tenantID, configured)
	if err != nil {
		return "", err
	}
	existing, found, err := findManagedSilence(silences, window)
	if err != nil {
		return "", err
	}
	if found {
		return existing.ID, nil
	}
	payload, err := json.Marshal(postableSilence{
		Matchers: managedMatchers(window), StartsAt: window.StartsAt.UTC(), EndsAt: window.EndsAt.UTC(),
		CreatedBy: "praxis-monitoring", Comment: managedSilenceComment(window.WindowID),
		Annotations: map[string]string{"praxis_window_id": window.WindowID},
	})
	if err != nil {
		return "", domain.ErrAlertSourceUnavailable
	}
	defer clear(payload)
	response, err := client.do(ctx, tenantID, configured, http.MethodPost, "/api/v2/silences", payload, "monitoring.silences", "write")
	if err != nil {
		return "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", domain.ErrAlertSourceUnavailable
	}
	var responseValue struct {
		SilenceID string `json:"silenceID"`
	}
	if err = decodeResponse(response, &responseValue); err != nil || !silenceIDPattern.MatchString(responseValue.SilenceID) {
		return "", domain.ErrAlertSourceUnavailable
	}
	return responseValue.SilenceID, nil
}

func (client *Client) DeleteSilence(ctx context.Context, tenantID, windowID, externalID string) (resultErr error) {
	if client == nil || ctx == nil || !tenantIDPattern.MatchString(tenantID) || !stableExternalID(windowID) || externalID != "" && !silenceIDPattern.MatchString(externalID) {
		return domain.ErrAlertSourceUnavailable
	}
	defer func() { client.recordAttempt(resultErr) }()
	configured, exists := client.profiles[tenantID]
	if !exists {
		return domain.ErrAlertSourceNotConfigured
	}
	silences, err := client.listSilences(ctx, tenantID, configured)
	if err != nil {
		return err
	}
	var found *silenceDocument
	for index := range silences {
		if silences[index].Annotations["praxis_window_id"] != windowID {
			continue
		}
		if found != nil || silences[index].CreatedBy != "praxis-monitoring" || silences[index].Comment != managedSilenceComment(windowID) {
			return domain.ErrAlertSourceUnavailable
		}
		found = &silences[index]
	}
	if found == nil {
		return nil
	}
	if externalID != "" && found.ID != externalID {
		return domain.ErrAlertSourceUnavailable
	}
	response, err := client.do(ctx, tenantID, configured, http.MethodDelete, "/api/v2/silence/"+url.PathEscape(found.ID), nil, "monitoring.silences", "write")
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusOK || response.StatusCode == http.StatusNotFound {
		_, _ = io.Copy(io.Discard, io.LimitReader(response.Body, 4<<10))
		return nil
	}
	return domain.ErrAlertSourceUnavailable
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

type silenceDocument struct {
	ID          string            `json:"id"`
	Status      silenceStatus     `json:"status"`
	UpdatedAt   time.Time         `json:"updatedAt"`
	Matchers    []silenceMatcher  `json:"matchers"`
	StartsAt    time.Time         `json:"startsAt"`
	EndsAt      time.Time         `json:"endsAt"`
	CreatedBy   string            `json:"createdBy"`
	Comment     string            `json:"comment"`
	Annotations map[string]string `json:"annotations"`
}

type silenceStatus struct {
	State string `json:"state"`
}

type silenceMatcher struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	IsRegex bool   `json:"isRegex"`
	IsEqual bool   `json:"isEqual"`
}

type postableSilence struct {
	Matchers    []silenceMatcher  `json:"matchers"`
	StartsAt    time.Time         `json:"startsAt"`
	EndsAt      time.Time         `json:"endsAt"`
	CreatedBy   string            `json:"createdBy"`
	Comment     string            `json:"comment"`
	Annotations map[string]string `json:"annotations"`
}

func (client *Client) listSilences(ctx context.Context, tenantID string, configured profile) ([]silenceDocument, error) {
	response, err := client.do(ctx, tenantID, configured, http.MethodGet, "/api/v2/silences?active=true&expired=true&pending=true", nil, "monitoring.silences", "read")
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, domain.ErrAlertSourceUnavailable
	}
	var values []silenceDocument
	if err = decodeResponse(response, &values); err != nil || len(values) > maximumAlerts {
		return nil, domain.ErrAlertSourceUnavailable
	}
	for _, value := range values {
		if !silenceIDPattern.MatchString(value.ID) || value.StartsAt.IsZero() || value.EndsAt.IsZero() || value.UpdatedAt.IsZero() ||
			len(value.Matchers) == 0 || len(value.Matchers) > 16 || len(value.Annotations) > 16 || !boundedStringMap(value.Annotations) {
			return nil, domain.ErrAlertSourceUnavailable
		}
	}
	return values, nil
}

func (client *Client) do(ctx context.Context, tenantID string, configured profile, method, suffix string, payload []byte, resource, action string) (*http.Response, error) {
	target := *configured.endpoint
	parts := strings.SplitN(suffix, "?", 2)
	target.Path = strings.TrimRight(target.Path, "/") + parts[0]
	if len(parts) == 2 {
		target.RawQuery = parts[1]
	}
	var body io.Reader
	if payload != nil {
		body = bytes.NewReader(payload)
	}
	request, err := http.NewRequestWithContext(ctx, method, target.String(), body)
	if err != nil {
		return nil, domain.ErrAlertSourceUnavailable
	}
	request.Header.Set("Accept", "application/json")
	if payload != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if configured.audience != "" {
		token, tokenErr := client.issuer.Token(ctx, tenantID, configured.audience, []serviceidentity.Grant{{Resource: resource, Action: action}})
		if tokenErr != nil {
			return nil, domain.ErrAlertSourceUnavailable
		}
		request.Header.Set("Authorization", "Bearer "+token.Bearer())
	}
	response, err := configured.httpClient.Do(request)
	if err != nil {
		return nil, domain.ErrAlertSourceUnavailable
	}
	return response, nil
}

func decodeResponse(response *http.Response, target any) error {
	if response == nil || !jsonContentType(response.Header.Get("Content-Type")) || response.ContentLength > maximumResponseBytes {
		return domain.ErrAlertSourceUnavailable
	}
	reader := io.LimitReader(response.Body, maximumResponseBytes+1)
	payload, err := io.ReadAll(reader)
	if err != nil || len(payload) > maximumResponseBytes {
		return domain.ErrAlertSourceUnavailable
	}
	defer clear(payload)
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(target); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) {
		return domain.ErrAlertSourceUnavailable
	}
	return nil
}

func findManagedSilence(values []silenceDocument, window operatordomain.MaintenanceWindow) (silenceDocument, bool, error) {
	var found *silenceDocument
	expectedMatchers := managedMatchers(window)
	for index := range values {
		value := &values[index]
		if value.Annotations["praxis_window_id"] != window.WindowID {
			continue
		}
		if found != nil || value.CreatedBy != "praxis-monitoring" || value.Comment != managedSilenceComment(window.WindowID) ||
			!value.StartsAt.Equal(window.StartsAt) || !value.EndsAt.Equal(window.EndsAt) || !sameMatchers(value.Matchers, expectedMatchers) {
			return silenceDocument{}, false, domain.ErrAlertSourceUnavailable
		}
		found = value
	}
	if found == nil {
		return silenceDocument{}, false, nil
	}
	return *found, true, nil
}

func managedMatchers(window operatordomain.MaintenanceWindow) []silenceMatcher {
	values := []silenceMatcher{{Name: "owner", Value: window.Owner, IsEqual: true}}
	if window.ServiceName != "" {
		values = append(values, silenceMatcher{Name: "service", Value: window.ServiceName, IsEqual: true})
	}
	if window.AlertName != "" {
		values = append(values, silenceMatcher{Name: "alertname", Value: window.AlertName, IsEqual: true})
	}
	sort.Slice(values, func(left, right int) bool { return values[left].Name < values[right].Name })
	return values
}

func sameMatchers(left, right []silenceMatcher) bool {
	if len(left) != len(right) {
		return false
	}
	leftCopy := append([]silenceMatcher(nil), left...)
	sort.Slice(leftCopy, func(first, second int) bool { return leftCopy[first].Name < leftCopy[second].Name })
	for index := range right {
		if leftCopy[index] != right[index] || leftCopy[index].IsRegex || !leftCopy[index].IsEqual {
			return false
		}
	}
	return true
}

func managedSilenceComment(windowID string) string {
	return "Praxis maintenance window " + windowID
}

func stableExternalID(value string) bool {
	if value == "" || len(value) > 191 {
		return false
	}
	for _, current := range value {
		if current >= 'a' && current <= 'z' || current >= 'A' && current <= 'Z' || current >= '0' && current <= '9' || current == '_' || current == '-' || current == '.' || current == ':' {
			continue
		}
		return false
	}
	return true
}

type alertDocument struct {
	Annotations  map[string]string `json:"annotations"`
	Receivers    []receiver        `json:"receivers"`
	Fingerprint  string            `json:"fingerprint"`
	StartsAt     time.Time         `json:"startsAt"`
	UpdatedAt    time.Time         `json:"updatedAt"`
	EndsAt       time.Time         `json:"endsAt"`
	Status       alertStatus       `json:"status"`
	Labels       map[string]string `json:"labels"`
	GeneratorURL string            `json:"generatorURL"`
}

type receiver struct {
	Name string `json:"name"`
}

type alertStatus struct {
	State       string   `json:"state"`
	SilencedBy  []string `json:"silencedBy"`
	InhibitedBy []string `json:"inhibitedBy"`
	MutedBy     []string `json:"mutedBy"`
}

func parseAlerts(payload []byte) ([]domain.ActiveAlert, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var document []alertDocument
	if err := decoder.Decode(&document); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) || len(document) > maximumAlerts {
		return nil, domain.ErrAlertSourceUnavailable
	}
	result := make([]domain.ActiveAlert, 0, len(document))
	seen := make(map[string]struct{}, len(document))
	for _, upstream := range document {
		if len(upstream.Labels) == 0 || len(upstream.Labels) > maximumLabels || len(upstream.Annotations) > maximumLabels || len(upstream.Receivers) > maximumLabels ||
			!boundedStringMap(upstream.Labels) || !boundedStringMap(upstream.Annotations) {
			return nil, domain.ErrAlertSourceUnavailable
		}
		if _, duplicate := seen[upstream.Fingerprint]; duplicate {
			return nil, domain.ErrAlertSourceUnavailable
		}
		seen[upstream.Fingerprint] = struct{}{}
		severity := domain.SeverityUnknown
		switch upstream.Labels["severity"] {
		case string(domain.SeverityCritical):
			severity = domain.SeverityCritical
		case string(domain.SeverityWarning):
			severity = domain.SeverityWarning
		case string(domain.SeverityInfo):
			severity = domain.SeverityInfo
		}
		value := domain.ActiveAlert{
			Fingerprint: upstream.Fingerprint, AlertName: upstream.Labels["alertname"], Owner: upstream.Labels["owner"],
			Service: upstream.Labels["service"], Severity: severity, BusinessImpact: upstream.Labels["business_impact"],
			State: domain.AlertState(upstream.Status.State), StartsAt: upstream.StartsAt.UTC(), UpdatedAt: upstream.UpdatedAt.UTC(), EndsAt: upstream.EndsAt.UTC(),
		}
		if value.Validate() != nil {
			return nil, domain.ErrAlertSourceUnavailable
		}
		result = append(result, value)
	}
	domain.SortAlerts(result)
	return result, nil
}

func boundedStringMap(value map[string]string) bool {
	for key, item := range value {
		if key == "" || len(key) > 191 || len(item) > 2048 || strings.ContainsAny(key, "\x00\r\n") || strings.ContainsRune(item, '\x00') {
			return false
		}
	}
	return true
}

func jsonContentType(value string) bool {
	value = strings.ToLower(strings.TrimSpace(strings.SplitN(value, ";", 2)[0]))
	return value == "application/json"
}

func validateEndpoint(raw string, development bool, networkScope string) (*url.URL, error) {
	value, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" {
		return nil, errors.New("Alertmanager endpoint is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(value.Hostname(), "."))
	loopback := host == "localhost" || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
	if value.Scheme != "https" && !(development && value.Scheme == "http" && networkScope == "loopback_development" && loopback) || host == "" || value.Host != strings.ToLower(value.Host) {
		return nil, errors.New("Alertmanager endpoint transport is unsafe")
	}
	if networkScope == "loopback_development" && (!development || !loopback) || loopback && networkScope != "loopback_development" {
		return nil, errors.New("loopback Alertmanager requires development mode")
	}
	rawPath := strings.TrimSpace(value.Path)
	cleaned := path.Clean("/" + strings.TrimPrefix(rawPath, "/"))
	if cleaned == "/." || rawPath != "" && cleaned != "/"+strings.Trim(strings.TrimPrefix(rawPath, "/"), "/") {
		return nil, errors.New("Alertmanager endpoint path is invalid")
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
				return nil, errors.New("Alertmanager destination changed")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, errors.New("resolve Alertmanager endpoint")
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
			return nil, errors.New("Alertmanager endpoint has no allowed address")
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
