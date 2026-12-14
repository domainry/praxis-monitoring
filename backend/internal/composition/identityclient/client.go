package identityclient

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	identityprincipal "github.com/domainry/domainry-identity-sdk/authorization/principal"
	identitybrowser "github.com/domainry/domainry-identity-sdk/browsergateway"
	identityremote "github.com/domainry/domainry-identity-sdk/remote"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	httpmonitoring "github.com/domainry/praxis-monitoring/internal/httpapi/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/netpolicy"
)

const (
	developmentBrowserApplicationCredential = "praxis-monitoring-local-browser-credential-2026"
)

type Config struct {
	Endpoint              string
	Issuer                string
	CatalogTenantID       string
	BrowserCredential     string
	BrowserCredentialFile string
	Development           bool
	DevelopmentHost       string
}

func ConfigFromEnvironment() (Config, error) {
	development, err := parseBooleanEnvironment("PRAXIS_MONITORING_DEVELOPMENT")
	if err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(os.Getenv("IDENTITY_TENANT_ID")) != "" || strings.TrimSpace(os.Getenv("IDENTITY_SERVICE_ACCESS_TOKEN")) != "" {
		return Config{}, errors.New("praxis-monitoring requires global Identity binding without static service credentials")
	}
	config := Config{
		Endpoint: strings.TrimSpace(os.Getenv("IDENTITY_ENDPOINT")), Issuer: strings.TrimSpace(os.Getenv("IDENTITY_ISSUER")),
		CatalogTenantID: strings.TrimSpace(os.Getenv("PRAXIS_IDENTITY_CATALOG_TENANT_ID")), Development: development,
		DevelopmentHost:       strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_DEVELOPMENT_IDENTITY_HOST")),
		BrowserCredential:     strings.TrimSpace(os.Getenv("IDENTITY_BROWSER_APPLICATION_CREDENTIAL")),
		BrowserCredentialFile: strings.TrimSpace(os.Getenv("IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE")),
	}
	if config.BrowserCredential == "" && config.BrowserCredentialFile == "" && config.Development {
		config.BrowserCredential = developmentBrowserApplicationCredential
	}
	return config, config.Validate()
}

func (config Config) Validate() error {
	if config.Endpoint == "" || config.Issuer == "" || config.CatalogTenantID == "" || config.BrowserCredential == "" && config.BrowserCredentialFile == "" ||
		config.BrowserCredential != "" && config.BrowserCredentialFile != "" {
		return errors.New("monitoring Identity configuration is incomplete")
	}
	_, err := validatedEndpoint(config.Endpoint, config.Development, config.DevelopmentHost)
	return err
}

type Client struct {
	binding       identitysdk.Binding
	authenticator identitysdk.PrincipalAuthenticator
}

func Open(ctx context.Context, config Config) (*Client, error) {
	if ctx == nil || config.Validate() != nil {
		return nil, errors.New("monitoring Identity client configuration is invalid")
	}
	endpoint, err := validatedEndpoint(config.Endpoint, config.Development, config.DevelopmentHost)
	if err != nil {
		return nil, err
	}
	httpClient, err := hardenedHTTPClient(endpoint, config.Development, config.DevelopmentHost)
	if err != nil {
		return nil, err
	}
	factory := identityremote.NewFactory(identityremote.Config{
		Endpoint: endpoint.String(), Issuer: config.Issuer, Audience: httpmonitoring.Audience,
		BrowserApplicationCredential: config.BrowserCredential, BrowserApplicationCredentialFile: config.BrowserCredentialFile,
		HTTPClient: httpClient, UserAgent: httpmonitoring.Audience, RequestTimeout: 10 * time.Second,
	})
	binding, err := factory.Open(ctx, identitysdk.ApplicationRef{ApplicationKey: identitysdk.ApplicationKey(httpmonitoring.Audience)})
	if err != nil {
		return nil, errors.New("open monitoring Identity binding")
	}
	closeOnError := func() { _ = binding.Close(context.Background()) }
	global, ok := binding.(identitysdk.GlobalApplicationBinding)
	if !ok || !global.IsGlobalApplication() {
		closeOnError()
		return nil, errors.New("monitoring Identity binding is not global")
	}
	authenticator, err := identityprincipal.NewAuthenticator(binding, identityprincipal.Options{MaxCacheTTL: time.Minute})
	if err != nil {
		closeOnError()
		return nil, errors.New("create monitoring principal authenticator")
	}
	return &Client{binding: binding, authenticator: authenticator}, nil
}

func (client *Client) Authenticator() identitysdk.PrincipalAuthenticator {
	if client == nil {
		return nil
	}
	return client.authenticator
}

func (client *Client) Authorization() identitysdk.Authorization {
	if client == nil || client.binding == nil {
		return nil
	}
	return client.binding.Authorization()
}

func (client *Client) BrowserGateway(config identitybrowser.Config) (*identitybrowser.Gateway, error) {
	if client == nil || client.binding == nil || config.ApplicationKey != identitysdk.ApplicationKey(httpmonitoring.Audience) {
		return nil, errors.New("monitoring browser Identity gateway is invalid")
	}
	return identitybrowser.New(client.binding, config)
}

func (client *Client) Close(ctx context.Context) error {
	if client == nil || client.binding == nil {
		return nil
	}
	return client.binding.Close(ctx)
}

func ReconcilePermissions(ctx context.Context, workload *serviceidentity.Client, tenantID string) error {
	if ctx == nil || workload == nil || strings.TrimSpace(tenantID) == "" {
		return errors.New("monitoring permission catalog workload is unavailable")
	}
	snapshot, err := workload.PermissionSourceSnapshot(ctx, tenantID, httpmonitoring.PermissionSourceOwner)
	if err != nil {
		return errors.New("read monitoring permission catalog")
	}
	request, err := identitysdk.NewPermissionReconcileRequest(httpmonitoring.PermissionSourceOwner, snapshot.SnapshotHash, httpmonitoring.PermissionDefinitions())
	if err != nil {
		return errors.New("build monitoring permission catalog")
	}
	receipt, err := workload.ReconcilePermissionCatalog(ctx, tenantID, request)
	if err != nil || receipt.ValidateFor(request) != nil {
		return errors.New("reconcile monitoring permission catalog")
	}
	return nil
}

func validatedEndpoint(raw string, development bool, developmentHost string) (*url.URL, error) {
	endpoint, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.RawQuery != "" || endpoint.Fragment != "" || endpoint.RawPath != "" || endpoint.Path != "" && endpoint.Path != "/" {
		return nil, errors.New("Identity endpoint is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(endpoint.Hostname(), "."))
	configuredDevelopmentHost := normalizeDevelopmentHost(developmentHost)
	if host == "" || developmentHost != "" && configuredDevelopmentHost == "" || !development && configuredDevelopmentHost != "" {
		return nil, errors.New("Identity endpoint host is invalid")
	}
	scheme := strings.ToLower(endpoint.Scheme)
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if scheme != "https" && !(development && scheme == "http" && (loopback || host == configuredDevelopmentHost)) || loopback && !development {
		return nil, errors.New("Identity endpoint transport is unsafe")
	}
	port := endpoint.Port()
	if port == "" {
		if scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	parsedPort, err := strconv.ParseUint(port, 10, 16)
	if err != nil || parsedPort == 0 {
		return nil, errors.New("Identity endpoint port is invalid")
	}
	endpoint.Scheme, endpoint.Host, endpoint.Path = scheme, net.JoinHostPort(host, port), ""
	return endpoint, nil
}

func hardenedHTTPClient(endpoint *url.URL, development bool, developmentHost string) (*http.Client, error) {
	host, port := endpoint.Hostname(), endpoint.Port()
	developmentServiceHost := development && normalizeDevelopmentHost(developmentHost) == host
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			addressHost, addressPort, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(strings.TrimSuffix(addressHost, "."), host) || addressPort != port {
				return nil, errors.New("Identity transport destination changed")
			}
			addresses, err := resolveAddresses(ctx, host)
			if err != nil {
				return nil, errors.New("resolve Identity endpoint")
			}
			for _, resolved := range addresses {
				if !allowedIdentityAddress(resolved, development, host, developmentServiceHost) {
					continue
				}
				connection, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.String(), port))
				if dialErr == nil {
					return connection, nil
				}
			}
			return nil, errors.New("Identity endpoint has no allowed address")
		},
		ForceAttemptHTTP2: true, MaxIdleConns: 20, MaxIdleConnsPerHost: 10, MaxConnsPerHost: 20,
		IdleConnTimeout: time.Minute, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 10 * time.Second,
		TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{Transport: transport, Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func resolveAddresses(ctx context.Context, host string) ([]netip.Addr, error) {
	if address, err := netip.ParseAddr(host); err == nil {
		return []netip.Addr{address.Unmap()}, nil
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

func allowedIdentityAddress(address netip.Addr, development bool, configuredHost string, developmentServiceHost bool) bool {
	address = address.Unmap()
	if netpolicy.IsAlwaysForbidden(address) {
		return false
	}
	loopbackHost := configuredHost == "localhost" || configuredHost == "127.0.0.1" || configuredHost == "::1"
	if development && loopbackHost {
		return address.IsLoopback()
	}
	if developmentServiceHost {
		return address.IsPrivate()
	}
	return !address.IsLoopback()
}

func normalizeDevelopmentHost(raw string) string {
	host := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(raw), "."))
	if host == "" || len(host) > 253 || net.ParseIP(host) != nil || host == "localhost" {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if label == "" || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, character := range label {
			if character >= 'a' && character <= 'z' || character >= '0' && character <= '9' || character == '-' {
				continue
			}
			return ""
		}
	}
	return host
}

func parseBooleanEnvironment(name string) (bool, error) {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" || value == "false" {
		return false, nil
	}
	if value == "true" {
		return true, nil
	}
	return false, errors.New(name + " must be true or false")
}
