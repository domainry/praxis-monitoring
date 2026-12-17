package httpapi

import (
	"errors"
	"net/http"
	"strings"

	monitoringsdk "github.com/domainry/domainry-monitoring-sdk"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	"github.com/domainry/praxis-monitoring/internal/httpapi/browseridentity"
	"github.com/domainry/praxis-monitoring/internal/httpapi/frontendmodule"
	"github.com/domainry/praxis-monitoring/internal/httpapi/middleware"
	httpmonitoring "github.com/domainry/praxis-monitoring/internal/httpapi/monitoring"
	"github.com/domainry/praxis-monitoring/internal/httpapi/operationsapi"
	"github.com/domainry/praxis-monitoring/internal/httpapi/ops"
)

type RouterDependencies struct {
	PermissionUsages   http.Handler
	Health             http.Handler
	Management         http.Handler
	BrowserIdentity    http.Handler
	FrontendModule     http.Handler
	Operations         http.Handler
	BusinessOperations http.Handler
	DurationHistogram  middleware.DurationObserver
}

func NewRouter(dependencies RouterDependencies) (http.Handler, error) {
	if dependencies.Health == nil || dependencies.Management == nil || dependencies.BrowserIdentity == nil || dependencies.FrontendModule == nil || dependencies.Operations == nil {
		return nil, errors.New("monitoring HTTP router dependencies are required")
	}
	router := http.NewServeMux()
	if dependencies.PermissionUsages != nil {
		router.Handle(serviceidentity.PermissionUsagePath, dependencies.PermissionUsages)
	}
	router.Handle("/live", dependencies.Health)
	router.Handle("/ready", dependencies.Health)
	router.Handle(httpmonitoring.ManagementBasePath+"/", dependencies.Management)
	router.Handle(browseridentity.BasePath+"/", dependencies.BrowserIdentity)
	router.Handle(frontendmodule.ModuleBasePath+"/", dependencies.FrontendModule)
	router.Handle(ops.MetricsPath, dependencies.Operations)
	router.Handle(monitoringsdk.InternalDescriptorPath, dependencies.Operations)
	router.Handle(monitoringsdk.InternalSnapshotPath, dependencies.Operations)
	if dependencies.BusinessOperations != nil {
		router.Handle(operationsapi.BasePath+"/", dependencies.BusinessOperations)
	}
	if dependencies.DurationHistogram != nil {
		return middleware.ObserveHTTPExemplars(router, dependencies.DurationHistogram, classifyRouteLabel), nil
	}
	return router, nil
}

func classifyRouteLabel(path string) string {
	switch path {
	case "/live":
		return "live"
	case "/ready":
		return "ready"
	case ops.MetricsPath:
		return "metrics"
	case monitoringsdk.InternalDescriptorPath:
		return "internal_descriptor"
	case monitoringsdk.InternalSnapshotPath:
		return "internal_snapshot"
	case serviceidentity.PermissionUsagePath:
		return "permission_usages"
	case httpmonitoring.ManagementBasePath + "/history":
		return "history"
	case httpmonitoring.ManagementBasePath + "/overview":
		return "overview"
	case httpmonitoring.ManagementBasePath + "/expert-links":
		return "expert_links"
	case httpmonitoring.ManagementBasePath + "/traces/search":
		return "traces_search"
	case httpmonitoring.ManagementBasePath + "/traces/detail":
		return "traces_detail"
	case httpmonitoring.ManagementBasePath + "/diagnosis-links":
		return "diagnosis_links"
	case httpmonitoring.ManagementBasePath + "/diagnosis/ai":
		return "diagnosis_ai"
	case httpmonitoring.ManagementBasePath + "/alerts/incident-timeline":
		return "incident_timeline"
	case httpmonitoring.ManagementBasePath + "/alerts/acknowledgements":
		return "alerts_acknowledgements"
	case httpmonitoring.ManagementBasePath + "/incidents/notes":
		return "incidents_notes"
	case httpmonitoring.ManagementBasePath + "/maintenance-windows":
		return "maintenance_windows"
	case httpmonitoring.ManagementBasePath + "/maintenance-windows/cancel":
		return "maintenance_cancel"
	}
	if strings.HasPrefix(path, browseridentity.BasePath+"/") {
		return "browser_identity"
	}
	if strings.HasPrefix(path, frontendmodule.ModuleBasePath+"/") {
		return "frontend_module"
	}
	return "other"
}
