package monitoring

import (
	"errors"
	"regexp"
	"sort"
	"time"
)

var (
	ErrAlertSourceNotConfigured = errors.New("alert source is not configured")
	ErrAlertSourceUnavailable   = errors.New("alert source is unavailable")
)

var (
	alertFingerprintPattern = regexp.MustCompile(`^[a-f0-9]{16}$`)
	alertNamePattern        = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9._:-]{0,190}$`)
)

type AlertAvailability string

const (
	AlertAvailable     AlertAvailability = "available"
	AlertNotConfigured AlertAvailability = "not_configured"
	AlertUnavailable   AlertAvailability = "unavailable"
)

type AlertState string

const (
	AlertStateActive      AlertState = "active"
	AlertStateSuppressed  AlertState = "suppressed"
	AlertStateUnprocessed AlertState = "unprocessed"
)

type ActiveAlert struct {
	Fingerprint    string     `json:"fingerprint"`
	AlertName      string     `json:"alert_name"`
	Owner          string     `json:"owner"`
	Service        string     `json:"service,omitempty"`
	Severity       Severity   `json:"severity"`
	BusinessImpact string     `json:"business_impact,omitempty"`
	State          AlertState `json:"state"`
	StartsAt       time.Time  `json:"starts_at"`
	UpdatedAt      time.Time  `json:"updated_at"`
	EndsAt         time.Time  `json:"ends_at"`
}

func (value ActiveAlert) HasValidIdentity() bool {
	return alertFingerprintPattern.MatchString(value.Fingerprint) &&
		alertNamePattern.MatchString(value.AlertName) &&
		stableKeyPattern.MatchString(value.Owner)
}

func (value ActiveAlert) HasValidServiceScope() bool {
	return value.Service == "" || stableKeyPattern.MatchString(value.Service)
}

func (value ActiveAlert) HasValidBusinessImpact() bool {
	return value.BusinessImpact == "" || stableKeyPattern.MatchString(value.BusinessImpact)
}

func (value ActiveAlert) HasValidTimestamps() bool {
	return !value.StartsAt.IsZero() && !value.UpdatedAt.IsZero() && !value.EndsAt.IsZero()
}

func (value ActiveAlert) MatchesServiceScope(module string) bool {
	return value.Service == "" || value.Service == module
}

func (value ActiveAlert) CorrelatesWithCandidate(candidate DiagnosisCandidate) bool {
	return value.Validate() == nil && value.Owner == candidate.Owner && value.MatchesServiceScope(candidate.Module)
}

func (value ActiveAlert) Validate() error {
	if !value.HasValidIdentity() || !value.HasValidServiceScope() || !value.HasValidBusinessImpact() || !value.HasValidTimestamps() {
		return ErrAlertSourceUnavailable
	}
	switch value.Severity {
	case SeverityCritical, SeverityWarning, SeverityInfo, SeverityUnknown:
	default:
		return ErrAlertSourceUnavailable
	}
	switch value.State {
	case AlertStateActive, AlertStateSuppressed, AlertStateUnprocessed:
	default:
		return ErrAlertSourceUnavailable
	}
	return nil
}

func IsAlertFingerprint(value string) bool {
	return alertFingerprintPattern.MatchString(value)
}

func SortAlerts(values []ActiveAlert) {
	sort.Slice(values, func(left, right int) bool {
		leftRank, rightRank := severityRank(values[left].Severity), severityRank(values[right].Severity)
		if leftRank != rightRank {
			return leftRank > rightRank
		}
		if !values[left].StartsAt.Equal(values[right].StartsAt) {
			return values[left].StartsAt.Before(values[right].StartsAt)
		}
		return values[left].Fingerprint < values[right].Fingerprint
	})
}
