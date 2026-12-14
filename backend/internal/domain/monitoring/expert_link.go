package monitoring

import (
	"errors"
	"regexp"
	"time"
)

var (
	ErrInvalidExpertLink = errors.New("expert link input is invalid")
	ErrNotConfigured     = errors.New("expert link is not configured")
)

var (
	traceIDPattern     = regexp.MustCompile(`^[a-f0-9]{32}$`)
	stableKeyPattern   = regexp.MustCompile(`^[a-z][a-z0-9_-]*(?:\.[a-z][a-z0-9_-]*)*$`)
	candidateIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:-]{0,190}$`)
)

type ExpertLinkKind string

const (
	ExpertLinkTrace ExpertLinkKind = "trace"
	ExpertLinkLogs  ExpertLinkKind = "logs"
)

func (kind ExpertLinkKind) IsSupported() bool {
	return kind == ExpertLinkTrace || kind == ExpertLinkLogs
}

type ExpertLinkRequest struct {
	Kind     ExpertLinkKind
	TraceID  string
	Service  string
	StartsAt time.Time
	EndsAt   time.Time
}

func (value ExpertLinkRequest) HasValidOptionalTraceID() bool {
	return value.TraceID == "" || (traceIDPattern.MatchString(value.TraceID) && value.TraceID != zeroTraceID)
}

func (value ExpertLinkRequest) HasValidService() bool {
	return len(value.Service) <= 191 && stableKeyPattern.MatchString(value.Service)
}

func (value ExpertLinkRequest) HasValidTimeRange() bool {
	return !value.StartsAt.IsZero() && !value.EndsAt.IsZero() && value.EndsAt.After(value.StartsAt)
}

func (value ExpertLinkRequest) IsValid() bool {
	return value.Kind.IsSupported() && value.HasValidOptionalTraceID() && value.HasValidService() && value.HasValidTimeRange()
}

func (value ExpertLinkRequest) Validate() error {
	if !value.IsValid() {
		return ErrInvalidExpertLink
	}
	return nil
}

type DiagnosisExpertLinkRequest struct {
	Kind        ExpertLinkKind
	CandidateID string
}

func (value DiagnosisExpertLinkRequest) IsValid() bool {
	return value.Kind.IsSupported() && candidateIDPattern.MatchString(value.CandidateID)
}

func (value DiagnosisExpertLinkRequest) Validate() error {
	if !value.IsValid() {
		return ErrInvalidExpertLink
	}
	return nil
}

type ExpertLink struct {
	Kind        ExpertLinkKind `json:"kind"`
	URL         string         `json:"url"`
	StartsAt    time.Time      `json:"starts_at"`
	EndsAt      time.Time      `json:"ends_at"`
	GeneratedAt time.Time      `json:"generated_at"`
}
