package monitoring

import (
	"context"
	"net/http"
	"time"

	"github.com/domainry/domainry-foundation/httpresponse"
)

type ReadinessCheck func(context.Context) error

func NewHealthHandler(check ReadinessCheck) http.Handler {
	return http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		response.Header().Set("Cache-Control", "no-store")
		response.Header().Set("X-Content-Type-Options", "nosniff")
		if request.URL.Path == "/ready" {
			ctx, cancel := context.WithTimeout(request.Context(), time.Second)
			defer cancel()
			if check == nil || check(ctx) != nil {
				httpresponse.WriteError(response, request, httpresponse.Failure{Status: http.StatusServiceUnavailable, Code: "monitoring.not_ready", Message: "not_ready"})
				return
			}
		}
		response.WriteHeader(http.StatusNoContent)
	})
}
