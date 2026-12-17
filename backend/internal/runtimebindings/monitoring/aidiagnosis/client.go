package aidiagnosis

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
	"strconv"
	"strings"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/netpolicy"
)

const (
	defaultTimeout       = 3 * time.Second
	maximumTimeout       = 10 * time.Second
	maximumResponseBytes = 32 << 10
)

var (
	tenantIDPattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	stableKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,62}$`)
)

type TokenIssuer interface {
	Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error)
}

type Config struct {
	RuntimeDir          string
	GatewayPublicOrigin string
	Development         bool
	Enabled             bool
	Endpoint            string
	Audience            string
	NetworkScope        string
	Timeout             time.Duration
	CacheMaxEntries     int
	CacheTTL            time.Duration
}

type Client struct {
	local       bool
	runtimeDir  string
	proofOrigin string
	enabled     bool
	endpoint    *url.URL
	audience    string
	issuer      TokenIssuer
	httpClient  *http.Client
	timeout     time.Duration
	cache       *BoundedCache
}

func ConfigFromEnvironment(development bool) Config {
	enabled := strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_ENABLED")), "true")
	timeout := defaultTimeout
	if raw := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_TIMEOUT_SECONDS")); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
			timeout = time.Duration(seconds) * time.Second
		}
	}
	cacheMaxEntries := defaultCacheMaxEntries
	if raw := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_CACHE_MAX_ENTRIES")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			cacheMaxEntries = parsed
		}
	}
	cacheTTL := defaultCacheTTL
	if raw := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_CACHE_TTL_SECONDS")); raw != "" {
		if seconds, err := strconv.Atoi(raw); err == nil && seconds > 0 {
			cacheTTL = time.Duration(seconds) * time.Second
		}
	}
	return Config{
		GatewayPublicOrigin: strings.TrimSpace(os.Getenv("PRAXIS_LLM_GATEWAY_PUBLIC_ORIGIN")),
		RuntimeDir:          strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_RUNTIME_DIR")),
		Development:         development,
		Enabled:             enabled,
		Endpoint:            strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_ENDPOINT")),
		Audience:            strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_AUDIENCE")),
		NetworkScope:        strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_AI_DIAGNOSIS_NETWORK_SCOPE")),
		Timeout:             timeout,
		CacheMaxEntries:     cacheMaxEntries,
		CacheTTL:            cacheTTL,
	}
}

func Open(config Config, issuer TokenIssuer) (*Client, error) {
	if !config.Enabled {
		return &Client{enabled: false}, nil
	}
	scope := strings.TrimSpace(config.NetworkScope)
	if scope != "public" && scope != "private_service" && scope != "loopback_development" {
		return nil, errors.New("AI diagnosis network scope is invalid")
	}
	audience := strings.TrimSpace(config.Audience)
	if audience != "" && !stableKeyPattern.MatchString(audience) {
		return nil, errors.New("AI diagnosis audience is invalid")
	}
	if config.RuntimeDir == "" && audience == "" && !(config.Development && scope == "loopback_development") {
		return nil, errors.New("AI diagnosis production profile requires service identity")
	}
	if audience != "" && issuer == nil {
		return nil, errors.New("AI diagnosis service identity issuer is required")
	}
	endpoint, err := validateEndpoint(config.Endpoint, config.Development, scope)
	if err != nil {
		return nil, err
	}
	if config.RuntimeDir != "" && (audience != "" || endpoint.Path != "" || scope == "public") {
		return nil, errors.New("gateway requires private origin and runtime identity only")
	}
	proofOrigin := endpoint.String()
	if config.RuntimeDir != "" && config.GatewayPublicOrigin != "" {
		// The Gateway authenticates the public URI even when transport uses an internal address.
		public, err := url.Parse(config.GatewayPublicOrigin)
		if err != nil || public.Scheme != "https" || public.Hostname() == "" || public.User != nil || public.Opaque != "" ||
			public.RawQuery != "" || public.ForceQuery || strings.Contains(config.GatewayPublicOrigin, "#") ||
			(public.Path != "" && public.Path != "/") || public.RawPath != "" ||
			(public.Port() != "" && public.Port() != "443") || strings.HasSuffix(public.Host, ":") {
			return nil, errors.New("invalid public gateway origin for diagnosis")
		}
		host := strings.ToLower(strings.TrimSuffix(public.Hostname(), "."))
		if host == "" {
			return nil, errors.New("invalid public gateway hostname")
		}
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
		proofOrigin = "https://" + host
	}
	local := config.Development && scope == "loopback_development" && config.RuntimeDir == "" && audience == "" && endpoint.Path == "/v1/chat/completions"
	timeout := config.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	if local {
		timeout = min(timeout, 25*time.Second)
	} else {
		timeout = min(timeout, maximumTimeout)
	}
	httpClient, err := directHTTPClient(endpoint, timeout, config.Development, scope)
	if err != nil {
		return nil, err
	}
	return &Client{
		local: local, enabled: true, runtimeDir: config.RuntimeDir, proofOrigin: proofOrigin,
		endpoint:   endpoint,
		audience:   audience,
		issuer:     issuer,
		httpClient: httpClient,
		timeout:    timeout,
		cache:      NewBoundedCache(config.CacheMaxEntries, config.CacheTTL),
	}, nil
}

func (client *Client) Enabled() bool {
	return client != nil && client.enabled
}

func (client *Client) CacheLen() int {
	if client == nil || client.cache == nil {
		return 0
	}
	return client.cache.Len()
}

func (client *Client) Diagnose(ctx context.Context, tenantID string, evidence domain.AIDiagnosisEvidence, now time.Time) domain.AIDiagnosisResult {
	if client == nil || !client.enabled {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisDisabled}
	}
	if ctx == nil || !tenantIDPattern.MatchString(tenantID) || evidence.Validate() != nil || now.IsZero() {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "evidence_invalid"}
	}
	now = now.UTC()
	if evidence.IsStale(now) {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "evidence_stale"}
	}
	evidenceHash, err := evidence.CacheKey()
	if err != nil {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "evidence_invalid"}
	}
	cacheKey := tenantID + ":" + evidenceHash
	var binding gatewayBinding
	if client.runtimeDir != "" {
		binding, err = client.binding(tenantID)
		if err != nil {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "binding_unavailable"}
		}
		cacheKey += ":" + binding.Workspace + ":" + binding.Route + ":" + binding.Revision
	}
	if cached, hit := client.cache.Get(cacheKey, now); hit {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisAvailable, Advisory: &cached}
	}

	body, err := json.Marshal(evidence)
	if err != nil {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "evidence_invalid"}
	}

	callCtx, cancel := context.WithTimeout(ctx, client.timeout)
	defer cancel()

	var request *http.Request
	if client.runtimeDir != "" {
		request, err = client.gatewayRequest(callCtx, binding, body)
	} else if client.local {
		request, err = localRequest(callCtx, client.endpoint.String(), evidence)
	} else {
		request, err = http.NewRequestWithContext(callCtx, http.MethodPost, client.endpoint.String(), bytes.NewReader(body))
	}
	if err != nil {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_error"}
	}
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Content-Type", "application/json")
	if client.audience != "" {
		token, tokenErr := client.issuer.Token(callCtx, tenantID, client.audience, []serviceidentity.Grant{{Resource: "monitoring.ai_diagnosis", Action: "read"}})
		if tokenErr != nil {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_auth_unavailable"}
		}
		request.Header.Set("Authorization", "Bearer "+token.Bearer())
	}

	response, err := client.httpClient.Do(request)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_timeout"}
		}
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_error"}
	}
	defer response.Body.Close()

	if response.StatusCode != http.StatusOK || !jsonContentType(response.Header.Get("Content-Type")) || response.ContentLength > maximumResponseBytes {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_error"}
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, maximumResponseBytes+1))
	if err != nil || len(payload) > maximumResponseBytes {
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_error"}
	}
	defer clear(payload)

	if client.runtimeDir != "" || client.local {
		var result struct {
			Choices []struct{ Message struct{ Content string } }
		}
		if json.Unmarshal(payload, &result) != nil || len(result.Choices) != 1 {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisUnavailable, Reason: "upstream_error"}
		}
		payload = []byte(result.Choices[0].Message.Content)
		defer clear(payload)
	}
	if client.local {
		payload, err = localOutput(payload, evidence)
		if err != nil {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "schema_invalid"}
		}
		defer clear(payload)
	}
	advisory, err := domain.ParseStrictAIDiagnosisOutput(payload, evidence, now)
	if err != nil {
		if errors.Is(err, domain.ErrAIDiagnosisQuarantined) {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "prompt_injection_or_policy_violation"}
		}
		return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "schema_invalid"}
	}

	if client.runtimeDir != "" {
		if len(advisory.EvidenceCodes) == 0 || len(advisory.SuggestedSteps) == 0 {
			return domain.AIDiagnosisResult{Status: domain.AIDiagnosisQuarantined, Reason: "schema_invalid"}
		}
		advisory.Model = binding.Route
	}
	client.cache.Put(cacheKey, advisory, now)
	return domain.AIDiagnosisResult{Status: domain.AIDiagnosisAvailable, Advisory: &advisory}
}

func jsonContentType(value string) bool {
	value = strings.ToLower(strings.TrimSpace(strings.SplitN(value, ";", 2)[0]))
	return value == "application/json"
}

func validateEndpoint(raw string, development bool, networkScope string) (*url.URL, error) {
	value, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" {
		return nil, errors.New("AI diagnosis endpoint is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(value.Hostname(), "."))
	loopback := host == "localhost" || net.ParseIP(host) != nil && net.ParseIP(host).IsLoopback()
	if value.Scheme != "https" && !(development && value.Scheme == "http" && networkScope == "loopback_development" && loopback) || host == "" || value.Host != strings.ToLower(value.Host) {
		return nil, errors.New("AI diagnosis endpoint transport is unsafe")
	}
	if networkScope == "loopback_development" && (!development || !loopback) || loopback && networkScope != "loopback_development" {
		return nil, errors.New("loopback AI diagnosis requires development mode")
	}
	rawPath := strings.TrimSpace(value.Path)
	cleaned := path.Clean("/" + strings.TrimPrefix(rawPath, "/"))
	if cleaned == "/." || rawPath != "" && cleaned != "/"+strings.Trim(strings.TrimPrefix(rawPath, "/"), "/") {
		return nil, errors.New("AI diagnosis endpoint path is invalid")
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
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			addressHost, addressPort, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(strings.TrimSuffix(addressHost, "."), host) || addressPort != port {
				return nil, errors.New("AI diagnosis destination changed")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, errors.New("resolve AI diagnosis endpoint")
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
			return nil, errors.New("AI diagnosis endpoint has no allowed address")
		},
		ForceAttemptHTTP2: true, MaxConnsPerHost: 8, MaxIdleConnsPerHost: 4, IdleConnTimeout: time.Minute,
		TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: timeout, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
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
