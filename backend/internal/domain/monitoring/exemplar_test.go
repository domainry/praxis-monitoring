package monitoring

import (
	"context"
	"testing"
)

func TestParseTraceparentValidatesW3CFormat(t *testing.T) {
	validSampled := "00-0123456789abcdef0123456789abcdef-0123456789abcdef-01"
	tc, ok := ParseTraceparent(validSampled)
	if !ok {
		t.Fatal("expected valid sampled traceparent")
	}
	if tc.TraceID != "0123456789abcdef0123456789abcdef" || tc.SpanID != "0123456789abcdef" || !tc.Sampled {
		t.Fatalf("unexpected trace context: %+v", tc)
	}

	validUnsampled := "00-0123456789abcdef0123456789abcdef-0123456789abcdef-00"
	tc, ok = ParseTraceparent(validUnsampled)
	if !ok || tc.Sampled {
		t.Fatalf("expected valid unsampled traceparent, got ok=%v tc=%+v", ok, tc)
	}

	ctx := ContextWithTraceContext(context.Background(), tc)
	loaded, ok := TraceContextFromContext(ctx)
	if !ok || loaded != tc {
		t.Fatalf("context round-trip mismatch: ok=%v loaded=%+v", ok, loaded)
	}

	invalidCases := []string{
		"",
		"00-00000000000000000000000000000000-0123456789abcdef-01",
		"00-0123456789abcdef0123456789abcdef-0000000000000000-01",
		"ff-0123456789abcdef0123456789abcdef-0123456789abcdef-01",
		"00-0123456789ABCDEF0123456789ABCDEF-0123456789abcdef-01",
		"00-0123456789abcdef0123456789abcdef-0123456789abcdef-01-extra",
		" 00-0123456789abcdef0123456789abcdef-0123456789abcdef-01",
		"00-short-0123456789abcdef-01",
		"00-0123456789abcdef0123456789abcdef-short-01",
		"00-0123456789abcdef0123456789abcdef-0123456789abcdef-zz",
	}
	for _, raw := range invalidCases {
		if _, ok := ParseTraceparent(raw); ok {
			t.Fatalf("expected invalid traceparent %q to be rejected", raw)
		}
	}
}
