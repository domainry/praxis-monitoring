package monitoring

import (
	"context"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const (
	maxExemplarLookupWindow = 6 * time.Hour
	zeroTraceID             = "00000000000000000000000000000000"
	zeroSpanID              = "0000000000000000"
)

var (
	ErrInvalidTraceContext = errors.New("trace context is invalid")
	ErrInvalidExemplar     = errors.New("trace exemplar is invalid")
	ErrExemplarNotFound    = errors.New("trace exemplar is not found")
)

var (
	spanIDPattern       = regexp.MustCompile(`^[a-f0-9]{16}$`)
	traceVersionPattern = regexp.MustCompile(`^[a-f0-9]{2}$`)
	traceFlagsPattern   = regexp.MustCompile(`^[a-f0-9]{2}$`)
)

type TraceContext struct {
	TraceID string
	SpanID  string
	Sampled bool
}

func (value TraceContext) HasValidTraceID() bool {
	return traceIDPattern.MatchString(value.TraceID) && value.TraceID != zeroTraceID
}

func (value TraceContext) HasValidSpanID() bool {
	return spanIDPattern.MatchString(value.SpanID) && value.SpanID != zeroSpanID
}

func (value TraceContext) IsValid() bool {
	return value.HasValidTraceID() && value.HasValidSpanID()
}

func ParseTraceparent(raw string) (TraceContext, bool) {
	if raw == "" || len(raw) > 256 || strings.TrimSpace(raw) != raw {
		return TraceContext{}, false
	}
	parts := strings.Split(raw, "-")
	if len(parts) < 4 {
		return TraceContext{}, false
	}
	version, traceID, spanID, flagsHex := parts[0], parts[1], parts[2], parts[3]
	if !traceVersionPattern.MatchString(version) || version == "ff" {
		return TraceContext{}, false
	}
	if version == "00" && len(parts) != 4 {
		return TraceContext{}, false
	}
	candidate := TraceContext{TraceID: traceID, SpanID: spanID}
	if !candidate.IsValid() || !traceFlagsPattern.MatchString(flagsHex) {
		return TraceContext{}, false
	}
	flags, err := strconv.ParseUint(flagsHex, 16, 8)
	if err != nil {
		return TraceContext{}, false
	}
	candidate.Sampled = (flags & 0x01) != 0
	return candidate, true
}

func (value TraceContext) Validate() error {
	if !value.IsValid() {
		return ErrInvalidTraceContext
	}
	return nil
}

type traceContextKey struct{}

func ContextWithTraceContext(ctx context.Context, value TraceContext) context.Context {
	if ctx == nil || value.Validate() != nil {
		return ctx
	}
	return context.WithValue(ctx, traceContextKey{}, value)
}

func TraceContextFromContext(ctx context.Context) (TraceContext, bool) {
	if ctx == nil {
		return TraceContext{}, false
	}
	value, ok := ctx.Value(traceContextKey{}).(TraceContext)
	if !ok || value.Validate() != nil {
		return TraceContext{}, false
	}
	return value, true
}

type TraceExemplar struct {
	TraceID    string
	SpanID     string
	Value      float64
	ObservedAt time.Time
}

func (value TraceExemplar) HasValidTraceID() bool {
	return traceIDPattern.MatchString(value.TraceID) && value.TraceID != zeroTraceID
}

func (value TraceExemplar) HasValidSpanID() bool {
	return spanIDPattern.MatchString(value.SpanID) && value.SpanID != zeroSpanID
}

func (value TraceExemplar) HasValidOptionalSpanID() bool {
	return value.SpanID == "" || value.HasValidSpanID()
}

func (value TraceExemplar) HasFiniteNonNegativeValue() bool {
	return !math.IsNaN(value.Value) && !math.IsInf(value.Value, 0) && value.Value >= 0
}

func (value TraceExemplar) HasObservationTime() bool {
	return !value.ObservedAt.IsZero()
}

func (value TraceExemplar) Validate() error {
	if !value.HasValidTraceID() || !value.HasValidOptionalSpanID() || !value.HasFiniteNonNegativeValue() || !value.HasObservationTime() {
		return ErrInvalidExemplar
	}
	return nil
}

func (value TraceExemplar) FormatOpenMetrics() (string, error) {
	if value.Validate() != nil || !value.HasValidSpanID() {
		return "", ErrInvalidExemplar
	}
	ts := float64(value.ObservedAt.UTC().UnixNano()) / 1e9
	return fmt.Sprintf(
		`# {trace_id=%q,span_id=%q} %s %s`,
		value.TraceID,
		value.SpanID,
		strconv.FormatFloat(value.Value, 'g', -1, 64),
		strconv.FormatFloat(ts, 'f', 3, 64),
	), nil
}

type ExemplarLookupRequest struct {
	Service  string
	StartsAt time.Time
	EndsAt   time.Time
}

func (value ExemplarLookupRequest) HasValidService() bool {
	return len(value.Service) <= 191 && stableKeyPattern.MatchString(value.Service)
}

func (value ExemplarLookupRequest) HasValidTimeWindow() bool {
	return !value.StartsAt.IsZero() && !value.EndsAt.IsZero() && value.EndsAt.After(value.StartsAt)
}

func (value ExemplarLookupRequest) WithinMaxLookupWindow() bool {
	return value.EndsAt.Sub(value.StartsAt) <= maxExemplarLookupWindow
}

func (value ExemplarLookupRequest) Validate() error {
	if !value.HasValidService() || !value.HasValidTimeWindow() || !value.WithinMaxLookupWindow() {
		return ErrInvalidExemplar
	}
	return nil
}

type HistogramLabel struct {
	Key   string
	Value string
}
