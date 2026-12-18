package ops

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
	monitoringsdk "github.com/domainry/domainry-monitoring-sdk"
	"github.com/domainry/domainry-monitoring-sdk/modulehost"
	"github.com/domainry/domainry-monitoring-sdk/openmetrics"
	"github.com/domainry/praxis-monitoring/internal/observability"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
)

const MetricsPath = "/metrics"

type ExemplarMetricsWriter interface {
	WriteOpenMetrics(io.Writer) error
}

type Routes struct {
	verifier        *serviceidentity.Verifier
	host            modulehost.Host
	exemplarWriters []ExemplarMetricsWriter
	mux             *http.ServeMux
}

func New(verifier *serviceidentity.Verifier, host modulehost.Host, exemplarWriters ...ExemplarMetricsWriter) (*Routes, error) {
	if verifier == nil || host == nil || host.Identity().Validate() != nil {
		return nil, errors.New("monitoring ops dependencies are required")
	}
	writers := make([]ExemplarMetricsWriter, 0, len(exemplarWriters))
	for _, writer := range exemplarWriters {
		if writer != nil {
			writers = append(writers, writer)
		}
	}
	routes := &Routes{verifier: verifier, host: host, exemplarWriters: writers, mux: http.NewServeMux()}
	routes.mux.HandleFunc("GET "+MetricsPath, routes.authorize(serviceidentity.Grant{Resource: "monitoring.metrics", Action: "read"}, routes.metrics))
	routes.mux.HandleFunc("GET "+monitoringsdk.InternalDescriptorPath, routes.authorize(serviceidentity.Grant{Resource: "monitoring.snapshot", Action: "read"}, routes.descriptor))
	routes.mux.HandleFunc("GET "+monitoringsdk.InternalSnapshotPath, routes.authorize(serviceidentity.Grant{Resource: "monitoring.snapshot", Action: "read"}, routes.snapshot))
	return routes, nil
}

func (routes *Routes) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	setSecurityHeaders(response.Header())
	if request == nil || request.URL == nil || request.URL.RawQuery != "" || request.ContentLength != 0 || request.Body != nil && request.Body != http.NoBody ||
		len(request.TransferEncoding) != 0 || len(request.Header.Values("Content-Type")) != 0 || len(request.Header.Values("Cookie")) != 0 || len(request.Header.Values("Origin")) != 0 {
		writeError(response, http.StatusBadRequest, "ops.request_invalid")
		return
	}
	for _, header := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Tenant-ID", "X-User-ID"} {
		if len(request.Header.Values(header)) != 0 {
			writeError(response, http.StatusBadRequest, "ops.request_invalid")
			return
		}
	}
	routes.mux.ServeHTTP(response, request)
}

func (routes *Routes) authorize(grant serviceidentity.Grant, next http.HandlerFunc) http.HandlerFunc {
	return func(response http.ResponseWriter, request *http.Request) {
		values := request.Header.Values("Authorization")
		if len(values) != 1 || !strings.HasPrefix(values[0], "Bearer ") || strings.Count(values[0], " ") != 1 {
			writeError(response, http.StatusUnauthorized, "ops.unauthorized")
			return
		}
		if _, err := routes.verifier.Verify(strings.TrimPrefix(values[0], "Bearer "), "praxis-monitoring", grant, time.Now().UTC()); err != nil {
			writeError(response, http.StatusForbidden, "ops.forbidden")
			return
		}
		next(response, request)
	}
}

func (routes *Routes) descriptor(response http.ResponseWriter, request *http.Request) {
	if !exactAccept(request, "application/json") {
		writeError(response, http.StatusBadRequest, "ops.accept_invalid")
		return
	}
	writeJSON(response, http.StatusOK, monitoringsdk.Descriptor{ProtocolVersion: monitoringsdk.ProtocolVersionV2, Mode: monitoringsdk.DeploymentModeSaaS, Capabilities: []string{monitoringsdk.CapabilitySnapshot}})
}

func (routes *Routes) snapshot(response http.ResponseWriter, request *http.Request) {
	if !exactAccept(request, "application/json") {
		writeError(response, http.StatusBadRequest, "ops.accept_invalid")
		return
	}
	snapshot, err := modulehost.CollectSnapshot(request.Context(), "praxis-monitoring", routes.host)
	if err != nil {
		writeError(response, http.StatusServiceUnavailable, "monitoring.snapshot_unavailable")
		return
	}
	writeJSON(response, http.StatusOK, snapshot)
}

func (routes *Routes) metrics(response http.ResponseWriter, request *http.Request) {
	if len(request.Header.Values("Accept")) > 1 {
		writeError(response, http.StatusBadRequest, "ops.accept_invalid")
		return
	}
	var output bytes.Buffer
	if err := openmetrics.WriteHost(request.Context(), &output, "praxis-monitoring", routes.host); err != nil {
		writeError(response, http.StatusServiceUnavailable, "monitoring.metrics_unavailable")
		return
	}
	for _, writer := range routes.exemplarWriters {
		if err := writer.WriteOpenMetrics(&output); err != nil {
			writeError(response, http.StatusServiceUnavailable, "monitoring.metrics_unavailable")
			return
		}
	}
	observability.WriteOTLPMetrics(&output, "praxis-monitoring")
	response.Header().Set("Content-Type", "application/openmetrics-text; version=1.0.0; charset=utf-8")
	response.WriteHeader(http.StatusOK)
	_, _ = response.Write(output.Bytes())
	_, _ = response.Write([]byte("# EOF\n"))
}

func setSecurityHeaders(header http.Header) {
	header.Set("Cache-Control", "no-store")
	header.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
}
func writeError(response http.ResponseWriter, status int, code string) {
	httpresponse.WriteError(response, nil, httpresponse.Failure{Status: status, Code: code, Message: code})
}
func writeJSON(response http.ResponseWriter, status int, value any) {
	httpresponse.WriteJSON(response, status, value)
}
func exactAccept(request *http.Request, expected string) bool {
	values := request.Header.Values("Accept")
	return len(values) == 1 && strings.ToLower(strings.TrimSpace(values[0])) == expected
}
