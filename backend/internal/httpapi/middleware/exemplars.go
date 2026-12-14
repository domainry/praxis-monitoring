package middleware

import (
	"net/http"
	"time"

	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

type DurationObserver interface {
	Observe(labels []monitoringdomain.HistogramLabel, value float64, trace *monitoringdomain.TraceContext, observedAt time.Time) bool
}

func ObserveHTTPExemplars(next http.Handler, observer DurationObserver, classifyRoute func(string) string) http.Handler {
	if next == nil || observer == nil {
		return next
	}
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		start := time.Now().UTC()
		var traceContext *monitoringdomain.TraceContext
		if parsed, ok := extractTraceContext(request); ok {
			traceCopy := parsed
			traceContext = &traceCopy
			request = request.WithContext(monitoringdomain.ContextWithTraceContext(request.Context(), parsed))
		}

		recorder := &statusRecorder{ResponseWriter: response, statusCode: http.StatusOK}
		next.ServeHTTP(recorder, request)

		route := "other"
		if classifyRoute != nil && request.URL != nil {
			route = classifyRoute(request.URL.Path)
		}
		duration := max(0.0, time.Since(start).Seconds())
		observer.Observe(
			[]monitoringdomain.HistogramLabel{
				{Key: "method", Value: normalizeMethodLabel(request.Method)},
				{Key: "route", Value: route},
				{Key: "status_class", Value: classifyStatusClass(recorder.statusCode)},
			},
			duration,
			traceContext,
			time.Now().UTC(),
		)
	})
}

func extractTraceContext(request *http.Request) (monitoringdomain.TraceContext, bool) {
	if request == nil {
		return monitoringdomain.TraceContext{}, false
	}
	if values := request.Header.Values("traceparent"); len(values) == 1 {
		if parsed, ok := monitoringdomain.ParseTraceparent(values[0]); ok {
			return parsed, true
		}
	}
	return monitoringdomain.TraceContextFromContext(request.Context())
}

func normalizeMethodLabel(method string) string {
	switch method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete, http.MethodHead, http.MethodOptions:
		return method
	default:
		return "OTHER"
	}
}

func classifyStatusClass(status int) string {
	switch {
	case status >= 200 && status < 300:
		return "2xx"
	case status >= 300 && status < 400:
		return "3xx"
	case status >= 400 && status < 500:
		return "4xx"
	case status >= 500 && status < 600:
		return "5xx"
	default:
		return "other"
	}
}

type statusRecorder struct {
	http.ResponseWriter
	statusCode  int
	wroteHeader bool
}

func (recorder *statusRecorder) WriteHeader(code int) {
	if !recorder.wroteHeader {
		recorder.statusCode = code
		recorder.wroteHeader = true
	}
	recorder.ResponseWriter.WriteHeader(code)
}

func (recorder *statusRecorder) Write(data []byte) (int, error) {
	if !recorder.wroteHeader {
		recorder.wroteHeader = true
	}
	return recorder.ResponseWriter.Write(data)
}

func (recorder *statusRecorder) Unwrap() http.ResponseWriter {
	return recorder.ResponseWriter
}
