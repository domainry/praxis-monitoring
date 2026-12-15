package monitoring

import "time"

type Availability string

const (
	AvailabilityAvailable     Availability = "available"
	AvailabilityUnknown       Availability = "unknown"
	AvailabilityStale         Availability = "stale"
	AvailabilityNotConfigured Availability = "not_configured"
)

type OwnerStatus string

const (
	OwnerStatusHealthy     OwnerStatus = "healthy"
	OwnerStatusDegraded    OwnerStatus = "degraded"
	OwnerStatusUnavailable OwnerStatus = "unavailable"
	OwnerStatusUnknown     OwnerStatus = "unknown"
)

type CapacityState string

const (
	CapacityStateNormal    CapacityState = "normal"
	CapacityStateWarning   CapacityState = "warning"
	CapacityStateCritical  CapacityState = "critical"
	CapacityStateExhausted CapacityState = "exhausted"
	CapacityStateUnknown   CapacityState = "unknown"
)

type QueueState string

const (
	QueueStateConverging    QueueState = "converging"
	QueueStateStable        QueueState = "stable"
	QueueStateGrowing       QueueState = "growing"
	QueueStateNotConverging QueueState = "not_converging"
	QueueStateUnknown       QueueState = "unknown"
)

type DependencyState string

const (
	DependencyAvailable     DependencyState = "available"
	DependencyDegraded      DependencyState = "degraded"
	DependencyUnavailable   DependencyState = "unavailable"
	DependencyUnknown       DependencyState = "unknown"
	DependencyNotConfigured DependencyState = "not_configured"
)

type SignalMeta struct {
	Availability  Availability `json:"availability"`
	Known         bool         `json:"known"`
	Stale         bool         `json:"stale"`
	ObservedAt    time.Time    `json:"observed_at,omitzero"`
	Source        string       `json:"source"`
	Unit          string       `json:"unit"`
	WindowSeconds int64        `json:"window_seconds,omitempty"`
	ErrorCode     string       `json:"error_code,omitempty"`
}

type CapacityObservation struct {
	Key                  string        `json:"key"`
	Owner                string        `json:"owner"`
	ResourceKind         string        `json:"resource_kind"`
	Meta                 SignalMeta    `json:"meta"`
	Current              *float64      `json:"current,omitempty"`
	ConfiguredLimit      *float64      `json:"configured_limit,omitempty"`
	EffectiveLimit       *float64      `json:"effective_limit,omitempty"`
	Reserved             *float64      `json:"reserved,omitempty"`
	Headroom             *float64      `json:"headroom,omitempty"`
	UtilizationRatio     *float64      `json:"utilization_ratio,omitempty"`
	ArrivalRate          *float64      `json:"arrival_rate,omitempty"`
	CompletionRate       *float64      `json:"completion_rate,omitempty"`
	NetGrowthRate        *float64      `json:"net_growth_rate,omitempty"`
	Backlog              *float64      `json:"backlog,omitempty"`
	OldestAgeSeconds     *float64      `json:"oldest_age_seconds,omitempty"`
	WaitCountTotal       *float64      `json:"wait_count_total,omitempty"`
	WaitDurationTotal    *float64      `json:"wait_duration_seconds_total,omitempty"`
	DrainETASeconds      *float64      `json:"drain_eta_seconds,omitempty"`
	ExhaustionETASeconds *float64      `json:"exhaustion_eta_seconds,omitempty"`
	State                CapacityState `json:"state"`
	ThresholdProfile     string        `json:"threshold_profile"`
}

type QueueObservation struct {
	Key              string     `json:"key"`
	Owner            string     `json:"owner"`
	Meta             SignalMeta `json:"meta"`
	Depth            *float64   `json:"depth,omitempty"`
	OldestAgeSeconds *float64   `json:"oldest_age_seconds,omitempty"`
	ArrivalRate      *float64   `json:"arrival_rate,omitempty"`
	CompletionRate   *float64   `json:"completion_rate,omitempty"`
	DrainETASeconds  *float64   `json:"drain_eta_seconds,omitempty"`
	CapacityKey      string     `json:"capacity_key,omitempty"`
	RetryCount       *float64   `json:"retry_count,omitempty"`
	DeadLetterCount  *float64   `json:"dead_letter_count,omitempty"`
	State            QueueState `json:"state"`
}

type DependencyObservation struct {
	Key            string          `json:"key"`
	Owner          string          `json:"owner"`
	Kind           string          `json:"kind"`
	Required       bool            `json:"required"`
	Meta           SignalMeta      `json:"meta"`
	State          DependencyState `json:"state"`
	LatencySeconds *float64        `json:"latency_seconds,omitempty"`
	ErrorRatio     *float64        `json:"error_ratio,omitempty"`
}

type SLOInput struct {
	Key       string     `json:"key"`
	Owner     string     `json:"owner"`
	Meta      SignalMeta `json:"meta"`
	Objective *float64   `json:"objective,omitempty"`
	Total     *float64   `json:"total,omitempty"`
	Good      *float64   `json:"good,omitempty"`
	Bad       *float64   `json:"bad,omitempty"`
}

type OwnerDescriptor struct {
	Owner            string
	Module           string
	Service          string
	FreshnessSeconds int64
}

type OwnerObservation struct {
	Descriptor   OwnerDescriptor
	ObservedAt   time.Time
	Status       OwnerStatus
	Capacities   []CapacityObservation
	Queues       []QueueObservation
	Dependencies []DependencyObservation
	SLOInputs    []SLOInput
}

type CollectionError struct {
	Owner string
	Code  string
}

type ObservationEnvelope struct {
	Owners []OwnerObservation
	Errors []CollectionError
}

type AlertFeed struct {
	Availability AlertAvailability `json:"availability"`
	CheckedAt    time.Time         `json:"checked_at"`
	Items        []ActiveAlert     `json:"items"`
}

type Overview struct {
	GeneratedAt           time.Time               `json:"generated_at"`
	Status                string                  `json:"status"`
	TargetCount           int                     `json:"target_count"`
	HealthyOwnerCount     int                     `json:"healthy_owner_count"`
	UnknownOwnerCount     int                     `json:"unknown_owner_count"`
	Diagnosis             DiagnosisReport         `json:"diagnosis"`
	Capacities            []CapacityObservation   `json:"capacities"`
	Queues                []QueueObservation      `json:"queues"`
	Dependencies          []DependencyObservation `json:"dependencies"`
	SLOInputs             []SLOInput              `json:"slo_inputs"`
	Alerts                AlertFeed               `json:"alerts"`
	ExpertLinksConfigured bool                    `json:"expert_links_configured"`
	Pipeline              PipelineSnapshot        `json:"pipeline"`
}
