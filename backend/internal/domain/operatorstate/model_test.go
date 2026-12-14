package operatorstate

import (
	"testing"
	"time"
)

func TestAcknowledgementBindsAlertOccurrence(t *testing.T) {
	principal := Principal{TenantID: "tenant-a", UserID: "user-a", AuthorizationRevision: "revision-a"}
	startsAt := time.Date(2026, time.December, 11, 1, 2, 3, 456789000, time.UTC)
	acknowledgedAt := startsAt.Add(time.Minute)

	value, err := NewAcknowledgement("ack-a", principal, "0123456789abcdef", startsAt, "Investigating the current firing alert", acknowledgedAt)
	if err != nil {
		t.Fatalf("create acknowledgement: %v", err)
	}
	if !value.AlertStartsAt.Equal(startsAt) {
		t.Fatalf("alert occurrence changed: got %s want %s", value.AlertStartsAt, startsAt)
	}

	if _, err = NewAcknowledgement("ack-b", principal, "0123456789abcdef", time.Time{}, "Investigating", acknowledgedAt); err == nil {
		t.Fatal("accepted acknowledgement without an alert occurrence timestamp")
	}
}

func TestOperatorTextRejectsCredentialMaterial(t *testing.T) {
	tests := []struct {
		name  string
		value string
		valid bool
	}{
		{name: "operational reason", value: "Investigating elevated request latency", valid: true},
		{name: "token terminology", value: "The provider token exchange failed", valid: true},
		{name: "bearer credential", value: "Bearer abcdefghijklmnopqrstuvwxyz012345", valid: false},
		{name: "assigned api key", value: "api_key=abcdefghijklmnopqrstuvwxyz012345", valid: false},
		{name: "private key", value: "-----BEGIN " + "PRIVATE" + " KEY-----", valid: false},
		{name: "jwt", value: "eyJabcdefghijk.eyJabcdefghijk.abcdefghijklmnop", valid: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := validText(test.value, 1, 512); got != test.valid {
				t.Fatalf("validText() = %t, want %t", got, test.valid)
			}
		})
	}
}
