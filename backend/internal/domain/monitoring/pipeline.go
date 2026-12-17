package monitoring

import (
	"errors"
	"time"
)

var (
	ErrPipelineNotConfigured = errors.New("monitoring pipeline is not configured")
	ErrPipelineUnavailable   = errors.New("monitoring pipeline is unavailable")
)

type PipelineAvailability string

const (
	PipelineAvailable     PipelineAvailability = "available"
	PipelineNotConfigured PipelineAvailability = "not_configured"
	PipelineUnavailable   PipelineAvailability = "unavailable"
)

type PipelineComponentState string

const (
	PipelineComponentHealthy     PipelineComponentState = "healthy"
	PipelineComponentUnavailable PipelineComponentState = "unavailable"
	PipelineComponentUnknown     PipelineComponentState = "unknown"
)

type PipelineComponent struct {
	Key        string                 `json:"key"`
	State      PipelineComponentState `json:"state"`
	ObservedAt time.Time              `json:"observed_at,omitzero"`
}

type PipelineSnapshot struct {
	Availability      PipelineAvailability `json:"availability"`
	CheckedAt         time.Time            `json:"checked_at"`
	LastSuccessAt     time.Time            `json:"last_success_at,omitzero"`
	DataSource        string               `json:"data_source,omitempty"`
	MissingComponents []string             `json:"missing_components,omitempty"`
	Stale             bool                 `json:"stale,omitempty"`
	Components        []PipelineComponent  `json:"components"`
}

func (value *PipelineSnapshot) RefreshFreshnessMetadata(dataSource string, lastSuccessAt time.Time) {
	if value == nil {
		return
	}
	if dataSource != "" {
		value.DataSource = dataSource
	}
	if !lastSuccessAt.IsZero() {
		value.LastSuccessAt = lastSuccessAt.UTC()
	}
	missing := make([]string, 0, len(value.Components))
	for _, component := range value.Components {
		if component.State == PipelineComponentUnknown || component.State == PipelineComponentUnavailable {
			missing = append(missing, component.Key)
		}
	}
	value.MissingComponents = missing
	value.Stale = value.Availability != PipelineAvailable || len(missing) > 0
}

func (value PipelineSnapshot) Validate() error {
	if value.CheckedAt.IsZero() || len(value.Components) != 6 {
		return ErrPipelineUnavailable
	}
	seen := make(map[string]struct{}, len(value.Components))
	for _, component := range value.Components {
		if !validPipelineComponent(component.Key) {
			return ErrPipelineUnavailable
		}
		if _, duplicate := seen[component.Key]; duplicate {
			return ErrPipelineUnavailable
		}
		seen[component.Key] = struct{}{}
		switch component.State {
		case PipelineComponentHealthy, PipelineComponentUnavailable:
			if component.ObservedAt.IsZero() {
				return ErrPipelineUnavailable
			}
		case PipelineComponentUnknown:
			if !component.ObservedAt.IsZero() {
				return ErrPipelineUnavailable
			}
		default:
			return ErrPipelineUnavailable
		}
	}
	switch value.Availability {
	case PipelineAvailable:
	case PipelineNotConfigured, PipelineUnavailable:
		for _, component := range value.Components {
			if component.State != PipelineComponentUnknown {
				return ErrPipelineUnavailable
			}
		}
	default:
		return ErrPipelineUnavailable
	}
	return nil
}

func validPipelineComponent(value string) bool {
	switch value {
	case "prometheus", "alertmanager", "collector", "tempo", "loki", "grafana":
		return true
	default:
		return false
	}
}

func EmptyPipeline(availability PipelineAvailability, now time.Time) PipelineSnapshot {
	dataSource := "prometheus_unavailable"
	if availability == PipelineNotConfigured {
		dataSource = "unconfigured"
	} else if availability == PipelineAvailable {
		dataSource = "prometheus"
	}
	snapshot := PipelineSnapshot{
		Availability: availability,
		CheckedAt:    now.UTC(),
		DataSource:   dataSource,
		Components: []PipelineComponent{
			{Key: "prometheus", State: PipelineComponentUnknown},
			{Key: "alertmanager", State: PipelineComponentUnknown},
			{Key: "collector", State: PipelineComponentUnknown},
			{Key: "tempo", State: PipelineComponentUnknown},
			{Key: "loki", State: PipelineComponentUnknown},
			{Key: "grafana", State: PipelineComponentUnknown},
		},
	}
	snapshot.RefreshFreshnessMetadata(dataSource, time.Time{})
	return snapshot
}
