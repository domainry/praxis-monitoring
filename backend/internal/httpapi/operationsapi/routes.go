package operationsapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	identityhttp "github.com/domainry/domainry-identity-sdk/httpmiddleware"
	"github.com/domainry/praxis-monitoring/internal/operations"
)

const BasePath = "/api/monitoring-operations/v1"

// TelemetryProbe supplies real live upstream health and queue depth for O01 diagnostics.
type TelemetryProbe interface {
	Probe(ctx context.Context, tenantID string) (upstreamKnown bool, upstreamHealthy bool, queueBacklog int)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func NewRoutes(authenticator identitysdk.PrincipalAuthenticator, store *operations.Store, probe TelemetryProbe) (http.Handler, error) {
	if authenticator == nil || store == nil {
		return nil, errors.New("operations API authenticator and store are required")
	}
	authMiddleware, err := identityhttp.New(authenticator)
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()

	mux.HandleFunc("GET "+BasePath+"/diagnostics", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identitysdk.PrincipalFromContext(r.Context())
		if !ok || !principal.Known {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthenticated"})
			return
		}
		upstreamKnown, upstreamHealthy, queueBacklog := false, false, 0
		if probe != nil {
			upstreamKnown, upstreamHealthy, queueBacklog = probe.Probe(r.Context(), principal.TenantID)
		}
		items := store.CollectDiagnostics(principal.TenantID, upstreamKnown, upstreamHealthy, queueBacklog)
		writeJSON(w, http.StatusOK, map[string]any{"items": items, "total": len(items)})
	})

	mux.HandleFunc("POST "+BasePath+"/data-control", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identitysdk.PrincipalFromContext(r.Context())
		if !ok || !principal.Known {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthenticated"})
			return
		}
		var body struct {
			CommandID        string `json:"command_id"`
			Action           string `json:"action"`
			TargetID         string `json:"target_id"`
			ExpectedRevision int64  `json:"expected_revision"`
			Concurrency      int    `json:"concurrency,omitempty"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}
		res, err := store.ExecuteDataControl(r.Context(), principal.TenantID, principal.UserID, body.CommandID, body.Action, body.TargetID, body.ExpectedRevision, body.Concurrency)
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, operations.ErrConflict):
				status = http.StatusConflict
			case errors.Is(err, operations.ErrTargetUnavailable):
				status = http.StatusBadGateway
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	mux.HandleFunc("PUT "+BasePath+"/schedules", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identitysdk.PrincipalFromContext(r.Context())
		if !ok || !principal.Known {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthenticated"})
			return
		}
		var body operations.ScheduleDefinition
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "invalid json"})
			return
		}
		body.TenantID = principal.TenantID
		// Derive owner_service from trusted identity if authenticated as a service/application principal
		if trustedService := trustedCallerService(principal); trustedService != "" {
			body.OwnerService = trustedService
		}
		saved, err := store.UpsertSchedule(body)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, saved)
	})

	mux.HandleFunc("POST "+BasePath+"/schedules/runs/{run_id}/recover", func(w http.ResponseWriter, r *http.Request) {
		principal, ok := identitysdk.PrincipalFromContext(r.Context())
		if !ok || !principal.Known {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"error": "unauthenticated"})
			return
		}
		// O03: NEVER trust owner_service from request body — derive strictly from verified principal!
		callerService := trustedCallerService(principal)
		res, err := store.RecoverDeadLetterRun(r.Context(), principal.TenantID, callerService, r.PathValue("run_id"))
		if err != nil {
			status := http.StatusBadRequest
			switch {
			case errors.Is(err, operations.ErrForbidden):
				status = http.StatusForbidden
			case errors.Is(err, operations.ErrNotFound):
				status = http.StatusNotFound
			case errors.Is(err, operations.ErrConflict):
				status = http.StatusConflict
			case errors.Is(err, operations.ErrRerunExecutorError):
				status = http.StatusBadGateway
			}
			writeJSON(w, status, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})

	return authMiddleware.Authenticate(mux), nil
}

func trustedCallerService(principal identitysdk.Principal) string {
	return strings.TrimSpace(principal.UserID)
}
