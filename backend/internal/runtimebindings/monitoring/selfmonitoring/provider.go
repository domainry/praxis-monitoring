package selfmonitoring

import (
	"context"
	"database/sql"
	"time"

	"github.com/domainry/domainry-monitoring-sdk/contract"
	"github.com/domainry/domainry-monitoring-sdk/modulehost"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/alertmanager"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/operatorstate"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/prometheuspipeline"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

const owner = "monitoring"

type Provider struct {
	database      *sql.DB
	ping          func(context.Context) error
	identityProbe func(context.Context) error
	targets       *targets.Collector
	alerts        *alertmanager.Client
	pipeline      *prometheuspipeline.Client
	operator      *operatorstate.Repository
	descriptor    contract.OwnerDescriptor
}

func (provider *Provider) WithIdentityProbe(probe func(context.Context) error) *Provider {
	provider.identityProbe = probe
	return provider
}

func NewProvider(database *sql.DB, ping func(context.Context) error, collector *targets.Collector, alerts *alertmanager.Client, pipeline *prometheuspipeline.Client, operator *operatorstate.Repository) *Provider {
	descriptor := contract.SealOwnerDescriptor(contract.OwnerDescriptor{
		Owner: owner, Module: "praxis-monitoring", Service: "praxis-monitoring", Topology: "saas", FreshnessSeconds: 60,
		CapacityKeys:   []string{"monitoring.alertmanager_profiles", "monitoring.database_connections", "monitoring.prometheus_profiles", "monitoring.targets"},
		DependencyKeys: []string{"monitoring.alertmanager", "monitoring.database", "monitoring.identity", "monitoring.prometheus", "monitoring.targets"},
		QueueKeys:      []string{"monitoring.silence_sync"}, SLOKeys: []string{}, ControlKeys: []string{},
	})
	return &Provider{database: database, ping: ping, targets: collector, alerts: alerts, pipeline: pipeline, operator: operator, descriptor: descriptor}
}

func (provider *Provider) Descriptor() contract.OwnerDescriptor { return provider.descriptor }

func (provider *Provider) Observe(ctx context.Context) (contract.OwnerObservation, error) {
	now := time.Now().UTC()
	stats := provider.database.Stats()
	maximum := float64(stats.MaxOpenConnections)
	current := float64(stats.InUse)
	databaseState := contract.CapacityStateNormal
	if maximum > 0 && current/maximum >= .9 {
		databaseState = contract.CapacityStateCritical
	} else if maximum > 0 && current/maximum >= .7 {
		databaseState = contract.CapacityStateWarning
	}
	targetStats := provider.targets.Stats()
	targetCurrent, targetLimit := float64(targetStats.ConfiguredTargets), float64(64)
	targetState := contract.CapacityStateNormal
	if targetCurrent/targetLimit >= .9 {
		targetState = contract.CapacityStateWarning
	}
	databaseDependency := contract.DependencyObservation{Key: "monitoring.database", Owner: owner, Kind: "database", Required: true, State: contract.DependencyAvailable, Meta: contract.AvailableMeta(now, "database_ping", "state", 0)}
	status := contract.OwnerStatusHealthy
	if provider.ping(ctx) != nil {
		databaseDependency = contract.DependencyObservation{Key: "monitoring.database", Owner: owner, Kind: "database", Required: true, State: contract.DependencyUnavailable, Meta: contract.AvailableMeta(now, "database_ping", "state", 0)}
		status = contract.OwnerStatusUnavailable
	}
	targetDependency := contract.DependencyObservation{Key: "monitoring.targets", Owner: owner, Kind: "service", Required: true}
	if targetStats.ConfiguredTargets == 0 {
		targetDependency.State = contract.DependencyNotConfigured
		targetDependency.Meta = contract.NotConfiguredMeta("target_collector", "state")
	} else if targetStats.LastCollectedAt.IsZero() {
		targetDependency.State = contract.DependencyUnknown
		targetDependency.Meta = contract.UnknownMeta("target_collector", "state", "collection_not_started")
	} else if targetStats.LastFailureCount > 0 {
		targetDependency.State = contract.DependencyDegraded
		targetDependency.Meta = contract.AvailableMeta(targetStats.LastCollectedAt, "target_collector", "state", 0)
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	} else {
		targetDependency.State = contract.DependencyAvailable
		targetDependency.Meta = contract.AvailableMeta(targetStats.LastCollectedAt, "target_collector", "state", 0)
	}
	alertStats := provider.alerts.Stats()
	alertProfiles := float64(alertStats.ConfiguredProfiles)
	alertDependency := contract.DependencyObservation{Key: "monitoring.alertmanager", Owner: owner, Kind: "service", Required: true}
	switch {
	case alertStats.ConfiguredProfiles == 0:
		alertDependency.State = contract.DependencyNotConfigured
		alertDependency.Meta = contract.NotConfiguredMeta("alertmanager_registry", "state")
	case alertStats.LastAttemptAt.IsZero():
		alertDependency.State = contract.DependencyUnknown
		alertDependency.Meta = contract.UnknownMeta("alertmanager_client", "state", "collection_not_started")
	case alertStats.LastAttemptFailed:
		alertDependency.State = contract.DependencyDegraded
		alertDependency.Meta = contract.AvailableMeta(alertStats.LastAttemptAt, "alertmanager_client", "state", 0)
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	default:
		alertDependency.State = contract.DependencyAvailable
		alertDependency.Meta = contract.AvailableMeta(alertStats.LastAttemptAt, "alertmanager_client", "state", 0)
	}
	pipelineStats := provider.pipeline.Stats()
	pipelineProfiles := float64(pipelineStats.ConfiguredProfiles)
	pipelineDependency := contract.DependencyObservation{Key: "monitoring.prometheus", Owner: owner, Kind: "service", Required: true}
	switch {
	case pipelineStats.ConfiguredProfiles == 0:
		pipelineDependency.State = contract.DependencyNotConfigured
		pipelineDependency.Meta = contract.NotConfiguredMeta("prometheus_registry", "state")
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	case pipelineStats.LastAttemptAt.IsZero():
		pipelineDependency.State = contract.DependencyUnknown
		pipelineDependency.Meta = contract.UnknownMeta("prometheus_pipeline", "state", "collection_not_started")
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	case pipelineStats.LastAttemptFailed:
		pipelineDependency.State = contract.DependencyDegraded
		pipelineDependency.Meta = contract.AvailableMeta(pipelineStats.LastAttemptAt, "prometheus_pipeline", "state", 0)
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	default:
		pipelineDependency.State = contract.DependencyAvailable
		pipelineDependency.Meta = contract.AvailableMeta(pipelineStats.LastAttemptAt, "prometheus_pipeline", "state", 0)
	}
	silenceQueue := contract.QueueObservation{Key: "monitoring.silence_sync", Owner: owner}
	silenceStats, silenceErr := provider.operator.SilenceSyncStats(ctx)
	if silenceErr != nil {
		silenceQueue.State = contract.QueueStateUnknown
		silenceQueue.Meta = contract.UnknownMeta("silence_sync_store", "operations", "queue_unavailable")
		if status == contract.OwnerStatusHealthy {
			status = contract.OwnerStatusDegraded
		}
	} else {
		depth := float64(silenceStats.Depth)
		silenceQueue.Depth = contract.Number(depth)
		silenceQueue.Meta = contract.AvailableMeta(now, "silence_sync_store", "operations", 0)
		silenceQueue.State = contract.QueueStateStable
		if !silenceStats.OldestCreatedAt.IsZero() {
			age := max(0, now.Sub(silenceStats.OldestCreatedAt).Seconds())
			silenceQueue.OldestAgeSeconds = contract.Number(age)
		}
		if silenceStats.Retrying > 0 {
			silenceQueue.State = contract.QueueStateGrowing
			if status == contract.OwnerStatusHealthy {
				status = contract.OwnerStatusDegraded
			}
		} else if silenceStats.Depth > 0 {
			silenceQueue.State = contract.QueueStateConverging
		}
	}
	identityDependency := contract.DependencyObservation{
		Key:      "monitoring.identity",
		Owner:    owner,
		Kind:     "service",
		Required: true,
		State:    contract.DependencyUnknown,
		Meta:     contract.UnknownMeta("identity_binding", "state", "freshness_unknown"),
	}
	if provider.identityProbe != nil {
		if err := provider.identityProbe(ctx); err != nil {
			identityDependency.State = contract.DependencyUnavailable
			identityDependency.Meta = contract.AvailableMeta(now, "identity_live_probe", "state", 0)
			if status == contract.OwnerStatusHealthy {
				status = contract.OwnerStatusDegraded
			}
		} else {
			identityDependency.State = contract.DependencyAvailable
			identityDependency.Meta = contract.AvailableMeta(now, "identity_live_probe", "state", 0)
		}
	}
	return contract.OwnerObservation{
		Descriptor: provider.descriptor, ObservedAt: now, Status: status,
		Capacities: []contract.CapacityObservation{
			{Key: "monitoring.alertmanager_profiles", Owner: owner, ResourceKind: "tenant_profiles", Meta: contract.AvailableMeta(now, "alertmanager_registry", "profiles", 0), Current: contract.Number(alertProfiles), ConfiguredLimit: contract.Number(float64(4096)), State: contract.CapacityStateNormal, ThresholdProfile: "registry_capacity"},
			{Key: "monitoring.database_connections", Owner: owner, ResourceKind: "connections", Meta: contract.AvailableMeta(now, "database_pool", "connections", 0), Current: contract.Number(current), ConfiguredLimit: contract.Number(maximum), State: databaseState, ThresholdProfile: "pool_utilization"},
			{Key: "monitoring.prometheus_profiles", Owner: owner, ResourceKind: "tenant_profiles", Meta: contract.AvailableMeta(now, "prometheus_registry", "profiles", 0), Current: contract.Number(pipelineProfiles), ConfiguredLimit: contract.Number(float64(4096)), State: contract.CapacityStateNormal, ThresholdProfile: "registry_capacity"},
			{Key: "monitoring.targets", Owner: owner, ResourceKind: "targets", Meta: contract.AvailableMeta(now, "target_registry", "targets", 0), Current: contract.Number(targetCurrent), ConfiguredLimit: contract.Number(targetLimit), State: targetState, ThresholdProfile: "target_registry"},
		},
		Queues: []contract.QueueObservation{silenceQueue},
		Dependencies: []contract.DependencyObservation{
			alertDependency,
			databaseDependency,
			identityDependency,
			pipelineDependency,
			targetDependency,
		},
		SLOInputs: []contract.SLOInput{}, Controls: []contract.ControlDescriptor{},
	}.Normalize(), nil
}

type Host struct{ provider modulehost.Provider }

func NewHost(provider modulehost.Provider) Host { return Host{provider: provider} }
func (Host) Identity() contract.Identity {
	return contract.Identity{ServiceName: "praxis-monitoring", ServiceVersion: "0.1.0", DeploymentID: "praxis-monitoring"}
}
func (host Host) Providers() []modulehost.Provider { return []modulehost.Provider{host.provider} }
