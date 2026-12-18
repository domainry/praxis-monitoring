package composition

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	identitysdk "github.com/domainry/domainry-identity-sdk"
	identitybrowser "github.com/domainry/domainry-identity-sdk/browsergateway"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	"github.com/domainry/praxis-monitoring/internal/composition/databasehost"
	"github.com/domainry/praxis-monitoring/internal/composition/identityclient"
	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	domain "github.com/domainry/praxis-monitoring/internal/domain/operatorstate"
	monitoringhandlers "github.com/domainry/praxis-monitoring/internal/handlers/monitoring"
	operatorhandlers "github.com/domainry/praxis-monitoring/internal/handlers/operatorstate"
	"github.com/domainry/praxis-monitoring/internal/httpapi"
	browseridentity "github.com/domainry/praxis-monitoring/internal/httpapi/browseridentity"
	frontendmodule "github.com/domainry/praxis-monitoring/internal/httpapi/frontendmodule"
	httpmonitoring "github.com/domainry/praxis-monitoring/internal/httpapi/monitoring"
	"github.com/domainry/praxis-monitoring/internal/httpapi/operationsapi"
	"github.com/domainry/praxis-monitoring/internal/httpapi/ops"
	"github.com/domainry/praxis-monitoring/internal/operations"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/aidiagnosis"
	alertmanagerbindings "github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/alertmanager"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/grafanalinks"
	operatorbindings "github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/operatorstate"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/prometheuspipeline"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/scrapecredentials"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/selfmonitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

type Runtime struct {
	Handler      http.Handler
	host         *databasehost.Host
	identity     *identityclient.Client
	workerCancel context.CancelFunc
	workerDone   chan struct{}
	scrapeDone   chan struct{}
	scrape       *scrapecredentials.Refresher
}

func buildWithOptions(ctx context.Context, options Options) (*Runtime, error) {
	if ctx == nil {
		return nil, errors.New("runtime context is required")
	}
	host, err := databasehost.Open(ctx, options.Database)
	if err != nil {
		return nil, err
	}
	closeHost := func() { _ = host.Close() }
	repository, err := operatorbindings.New(host.Database(), host.Profile(), host.Renderer())
	if err != nil {
		closeHost()
		return nil, err
	}
	coordinator, err := databasehost.NewMigrationCoordinator(host)
	if err != nil || operatorbindings.ApplyMigrations(ctx, coordinator, repository) != nil {
		closeHost()
		return nil, errors.New("prepare monitoring database")
	}
	identity, err := identityclient.Open(ctx, options.Identity)
	if err != nil {
		closeHost()
		return nil, err
	}
	closeIdentity := func() { _ = identity.Close(context.Background()) }
	workload, err := serviceidentity.NewClient(serviceidentity.ClientConfig{
		Endpoint: options.Identity.Endpoint, ApplicationKey: httpmonitoring.Audience,
		KeyID: options.WorkloadKeyID, PrivateKeyFile: options.WorkloadPrivateKeyFile,
		Development: options.Identity.Development, DevelopmentHost: options.Identity.DevelopmentHost,
	})
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, errors.New("open monitoring workload identity")
	}
	if err = identityclient.ReconcilePermissions(ctx, workload, options.Identity.CatalogTenantID); err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	collector, err := targets.Open(options.Targets, workload)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	expertLinks, err := grafanalinks.Open(options.ExpertLinks)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	alertmanagerClient, err := alertmanagerbindings.Open(options.Alertmanager, workload)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	pipelineClient, err := prometheuspipeline.Open(options.PrometheusPipeline, workload)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	aiDiagnosisClient, err := aidiagnosis.Open(options.AIDiagnosis, workload)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	verifier, err := serviceidentity.LoadVerifier(options.ServiceIssuer, options.ServiceTrustBundleFile)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, errors.New("open monitoring service principal verifier")
	}
	durationHistogram, err := selfmonitoring.NewHTTPDurationHistogram()
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	identityProbeClient := &http.Client{Timeout: 2 * time.Second}
	identityLiveURL := strings.TrimRight(strings.TrimSpace(options.Identity.Endpoint), "/") + "/live"
	selfProvider := selfmonitoring.NewProvider(host.Database(), host.Ping, collector, alertmanagerClient, pipelineClient, repository).
		WithIdentityProbe(func(probeCtx context.Context) error {
			req, reqErr := http.NewRequestWithContext(probeCtx, http.MethodGet, identityLiveURL, nil)
			if reqErr != nil {
				return reqErr
			}
			resp, respErr := identityProbeClient.Do(req)
			if respErr != nil {
				return respErr
			}
			_ = resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return errors.New("identity live probe returned non-2xx")
			}
			return nil
		})
	selfHost := selfmonitoring.NewHost(selfProvider)
	opsRoutes, err := ops.New(verifier, selfHost, durationHistogram)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	clock := systemClock{}
	operatorCapabilities := &operatorCapabilities{Repository: repository, Client: alertmanagerClient, randomIDs: randomIDs{}, systemClock: clock}
	application := monitoringApplication{collector: collector, alerts: alertmanagerClient, pipeline: pipelineClient, expertLinks: expertLinks, aiDiagnosis: aiDiagnosisClient, operator: operatorCapabilities}
	application.overviewCache = monitoringhandlers.NewCachedOverviewBuilder(application, 10*time.Second, 2048)
	management, err := httpmonitoring.New(httpmonitoring.Dependencies{
		Authenticator: identity.Authenticator(), Authorization: identity.Authorization(), Application: application,
		Security: repository, Clock: clock, AllowedOrigins: options.ManagementOrigins, Development: options.Identity.Development,
	})
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	browserGateway, err := identity.BrowserGateway(identitybrowser.Config{
		AllowGlobalApplication: true, ApplicationKey: identitysdk.ApplicationKey(httpmonitoring.Audience),
		Cookie: identitybrowser.CookieConfig{Name: "praxis_monitoring_identity_refresh", Path: browseridentity.BasePath, Secure: !options.Identity.Development, SameSite: http.SameSiteLaxMode},
	})
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	browserRoutes, err := browseridentity.NewRoutes(browserGateway)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	frontendRoutes, err := frontendmodule.NewRoutes()
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	health := httpmonitoring.NewHealthHandler(host.Ping)
	usageRoutes, err := httpmonitoring.NewPermissionUsageRoutes(verifier, options.Identity.CatalogTenantID)
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	opsStore, err := operations.NewStore(host.Database())
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	businessOps, err := operationsapi.NewRoutes(identity.Authenticator(), opsStore, liveTelemetryProbe{collector: application})
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	router, err := httpapi.NewRouter(httpapi.RouterDependencies{
		PermissionUsages: usageRoutes,
		Health:           health, Management: management, BrowserIdentity: browserRoutes,
		FrontendModule: frontendRoutes, Operations: opsRoutes, BusinessOperations: businessOps,
		DurationHistogram: durationHistogram,
	})
	if err != nil {
		closeIdentity()
		closeHost()
		return nil, err
	}
	var scraper *scrapecredentials.Refresher
	metricTargets := collector.MetricCredentialTargets()
	if len(metricTargets) > 0 && options.ScrapeCredentials.Directory != "" {
		scrapeIssuer, issuerErr := serviceidentity.NewClient(serviceidentity.ClientConfig{
			Endpoint: options.Identity.Endpoint, ApplicationKey: "praxis-prometheus-scraper",
			KeyID: options.ScraperWorkloadKeyID, PrivateKeyFile: options.ScraperWorkloadPrivateKeyFile,
			Development: options.Identity.Development, DevelopmentHost: options.Identity.DevelopmentHost,
		})
		if issuerErr != nil {
			closeIdentity()
			closeHost()
			return nil, errors.New("open scrape workload identity")
		}
		scraper, err = scrapecredentials.Open(options.ScrapeCredentials, scrapeIssuer, metricTargets)
		if err != nil {
			closeIdentity()
			closeHost()
			return nil, err
		}
		primeContext, cancel := context.WithTimeout(ctx, 15*time.Second)
		err = scraper.Prime(primeContext)
		cancel()
		if err != nil {
			_ = scraper.Close()
			closeIdentity()
			closeHost()
			return nil, err
		}
	}
	workerID, err := randomIDs{}.NewID("silenceworker")
	if err != nil {
		if scraper != nil {
			_ = scraper.Close()
		}
		closeIdentity()
		closeHost()
		return nil, err
	}
	workerContext, workerCancel := context.WithCancel(context.Background())
	workerDone := make(chan struct{})
	go runSilenceSyncWorker(workerContext, workerDone, application, workerID)
	if catalogTenant := strings.TrimSpace(options.Identity.CatalogTenantID); catalogTenant != "" {
		go func() {
			refresh := func() {
				probeCtx, cancel := context.WithTimeout(workerContext, 15*time.Second)
				defer cancel()
				if _, err := application.Overview(probeCtx, catalogTenant); err != nil && workerContext.Err() == nil {
					slog.Warn("monitoring background overview refresh failed", "tenant_id", catalogTenant, "error", err)
				}
			}
			refresh()
			ticker := time.NewTicker(60 * time.Second)
			defer ticker.Stop()
			for {
				select {
				case <-workerContext.Done():
					return
				case <-ticker.C:
					refresh()
				}
			}
		}()
	}
	var scrapeDone chan struct{}
	if scraper != nil {
		scrapeDone = make(chan struct{})
		go func() {
			defer close(scrapeDone)
			_ = scraper.Run(workerContext)
		}()
	}
	return &Runtime{Handler: router, host: host, identity: identity, workerCancel: workerCancel, workerDone: workerDone, scrapeDone: scrapeDone, scrape: scraper}, nil
}

type monitoringApplication struct {
	collector     *targets.Collector
	alerts        *alertmanagerbindings.Client
	pipeline      *prometheuspipeline.Client
	expertLinks   *grafanalinks.Builder
	aiDiagnosis   *aidiagnosis.Client
	operator      *operatorCapabilities
	overviewCache *monitoringhandlers.CachedOverviewBuilder
}

func (application monitoringApplication) History(ctx context.Context, tenantID, window string) (monitoringdomain.History, error) {
	return application.pipeline.History(ctx, tenantID, window, application.operator.Now())
}

func (application monitoringApplication) Overview(ctx context.Context, tenantID string) (monitoringhandlers.Overview, error) {
	var (
		overview monitoringhandlers.Overview
		err      error
	)
	if application.overviewCache != nil {
		overview, err = application.overviewCache.Build(ctx, tenantID, application.operator.Now())
	} else {
		overview, err = monitoringhandlers.BuildOverview(ctx, application, tenantID, application.operator.Now())
	}
	if err != nil {
		return monitoringhandlers.Overview{}, err
	}
	overview.ExpertLinksConfigured = application.expertLinks.Configured(tenantID)
	return overview, nil
}

func (application monitoringApplication) AIDiagnosis(ctx context.Context, tenantID string) (monitoringdomain.DiagnosisWithAI, error) {
	return monitoringhandlers.BuildAIDiagnosis(ctx, application, tenantID, application.operator.Now())
}

func (application monitoringApplication) ExpertLink(ctx context.Context, tenantID string, input monitoringdomain.ExpertLinkRequest) (monitoringdomain.ExpertLink, error) {
	return monitoringhandlers.BuildExpertLink(ctx, application, tenantID, input, application.operator.Now())
}

func (application monitoringApplication) DiagnosisExpertLink(ctx context.Context, tenantID string, input monitoringdomain.DiagnosisExpertLinkRequest) (monitoringdomain.ExpertLink, error) {
	return monitoringhandlers.BuildDiagnosisExpertLink(ctx, application, tenantID, input, application.operator.Now())
}

func (application monitoringApplication) IncidentTimeline(ctx context.Context, tenantID, fingerprint string, alertStartsAt time.Time) (domain.IncidentTimeline, error) {
	return operatorhandlers.ReadIncidentTimeline(ctx, application.operator, tenantID, fingerprint, alertStartsAt)
}

func (application monitoringApplication) Acknowledge(ctx context.Context, principal domain.Principal, fingerprint string, alertStartsAt time.Time, reason, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.Acknowledgement, bool, error) {
	return operatorhandlers.Acknowledge(ctx, application.operator, operatorhandlers.AcknowledgeInput{
		Principal: principal, AlertFingerprint: fingerprint, AlertStartsAt: alertStartsAt, Reason: reason, IdempotencyKey: idempotencyKey, SuccessAudit: successAudit,
	})
}

func (application monitoringApplication) AppendNote(ctx context.Context, principal domain.Principal, fingerprint string, alertStartsAt time.Time, body, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.OperatorNote, bool, error) {
	return operatorhandlers.AppendNote(ctx, application.operator, operatorhandlers.AppendNoteInput{
		Principal: principal, AlertFingerprint: fingerprint, AlertStartsAt: alertStartsAt, Body: body, IdempotencyKey: idempotencyKey, SuccessAudit: successAudit,
	})
}

func (application monitoringApplication) CreateMaintenance(ctx context.Context, principal domain.Principal, owner, serviceName, alertName, reason string, startsAt, endsAt time.Time, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error) {
	return operatorhandlers.CreateMaintenanceWindow(ctx, application.operator, operatorhandlers.MaintenanceInput{
		Principal: principal, Owner: owner, ServiceName: serviceName, AlertName: alertName, Reason: reason,
		StartsAt: startsAt, EndsAt: endsAt, IdempotencyKey: idempotencyKey, SuccessAudit: successAudit,
	})
}

func (application monitoringApplication) CancelMaintenance(ctx context.Context, principal domain.Principal, windowID string, expectedVersion uint64, idempotencyKey string, successAudit domain.ManagementSecurityEvent) (domain.MaintenanceWindow, bool, error) {
	return operatorhandlers.CancelMaintenanceWindow(ctx, application.operator, principal, windowID, expectedVersion, idempotencyKey, successAudit)
}

func (application monitoringApplication) ListMaintenance(ctx context.Context, tenantID string, page, pageSize int) ([]domain.MaintenanceWindow, int64, error) {
	return application.operator.ListMaintenanceWindowsPage(ctx, tenantID, application.operator.Now(), page, pageSize)
}

func (application monitoringApplication) Collect(ctx context.Context, tenantID string) []monitoringdomain.TargetSnapshot {
	return application.collector.Collect(ctx, tenantID)
}

func (application monitoringApplication) ListActive(ctx context.Context, tenantID string) ([]monitoringdomain.ActiveAlert, error) {
	return application.alerts.ListActive(ctx, tenantID)
}

func (application monitoringApplication) Read(ctx context.Context, tenantID string, now time.Time) (monitoringdomain.PipelineSnapshot, error) {
	return application.pipeline.Read(ctx, tenantID, now)
}

func (application monitoringApplication) QueryExemplar(ctx context.Context, tenantID string, request monitoringdomain.ExemplarLookupRequest) (monitoringdomain.TraceExemplar, error) {
	return application.pipeline.QueryExemplar(ctx, tenantID, request)
}

func (application monitoringApplication) Diagnose(ctx context.Context, tenantID string, evidence monitoringdomain.AIDiagnosisEvidence, now time.Time) monitoringdomain.AIDiagnosisResult {
	return application.aiDiagnosis.Diagnose(ctx, tenantID, evidence, now)
}

type liveTelemetryProbe struct {
	collector monitoringApplication
}

func (p liveTelemetryProbe) Probe(ctx context.Context, tenantID string) (bool, bool, int) {
	snapshots := p.collector.Collect(ctx, tenantID)
	if len(snapshots) == 0 {
		return false, false, 0
	}
	knownCount := 0
	healthy := true
	backlog := 0
	for _, snap := range snapshots {
		if snap.FailureCode != "" {
			healthy = false
			continue
		}
		knownCount++
		if len(snap.Envelope.Errors) > 0 {
			healthy = false
		}
		for _, owner := range snap.Envelope.Owners {
			if owner.Status == monitoringdomain.OwnerStatusUnavailable || owner.Status == monitoringdomain.OwnerStatusDegraded {
				healthy = false
			}
			for _, q := range owner.Queues {
				if q.Depth != nil && *q.Depth > 0 {
					backlog += int(*q.Depth)
				}
				if q.DeadLetterCount != nil && *q.DeadLetterCount > 0 {
					backlog += int(*q.DeadLetterCount)
				}
			}
		}
	}
	if knownCount == 0 {
		return false, false, backlog
	}
	return true, healthy, backlog
}

func (application monitoringApplication) Build(ctx context.Context, tenantID string, request monitoringdomain.ExpertLinkRequest, now time.Time) (monitoringdomain.ExpertLink, error) {
	return application.expertLinks.Build(ctx, tenantID, request, now)
}

type operatorCapabilities struct {
	*operatorbindings.Repository
	*alertmanagerbindings.Client
	randomIDs
	systemClock
}

func runSilenceSyncWorker(ctx context.Context, done chan<- struct{}, application monitoringApplication, workerID string) {
	defer close(done)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	config := operatorhandlers.SilenceSyncConfig{
		WorkerID: workerID, Lease: 45 * time.Second, Limit: 32,
		RetryBase: 5 * time.Second, MaxRetryDelay: 15 * time.Minute,
	}
	for {
		iteration, cancel := context.WithTimeout(ctx, 25*time.Second)
		_, _ = operatorhandlers.DispatchSilenceSync(iteration, application.operator, config)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now().UTC() }

type randomIDs struct{}

func (randomIDs) NewID(prefix string) (string, error) {
	if prefix == "" {
		return "", errors.New("identifier prefix is required")
	}
	value := make([]byte, 20)
	if _, err := rand.Read(value); err != nil {
		return "", errors.New("generate identifier")
	}
	return prefix + "_" + hex.EncodeToString(value), nil
}

func (runtime *Runtime) Close() error {
	if runtime == nil {
		return nil
	}
	if runtime.workerCancel != nil {
		runtime.workerCancel()
	}
	if runtime.workerDone != nil {
		select {
		case <-runtime.workerDone:
		case <-time.After(5 * time.Second):
		}
	}
	if runtime.scrapeDone != nil {
		select {
		case <-runtime.scrapeDone:
		case <-time.After(5 * time.Second):
		}
	}
	var scrapeErr error
	if runtime.scrape != nil {
		scrapeErr = runtime.scrape.Close()
	}
	var identityErr error
	if runtime.identity != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		identityErr = runtime.identity.Close(ctx)
		cancel()
	}
	var databaseErr error
	if runtime.host != nil {
		databaseErr = runtime.host.Close()
	}
	return errors.Join(scrapeErr, identityErr, databaseErr)
}

func (application monitoringApplication) AlertAnalysis(ctx context.Context, tenant, fingerprint string, started time.Time) (monitoringdomain.AlertAnalysis, error) {
	alerts, err := application.ListActive(ctx, tenant)
	if err != nil {
		return monitoringdomain.AlertAnalysis{}, err
	}
	for _, a := range alerts {
		if a.Fingerprint != fingerprint || !a.StartsAt.Equal(started) {
			continue
		}
		metrics := application.pipeline.AlertMetrics(ctx, tenant, a)
		return monitoringhandlers.AnalyzeAlert(ctx, application, tenant, a, metrics, application.operator.Now()), nil
	}
	return monitoringdomain.AlertAnalysis{}, domain.ErrConflict
}
