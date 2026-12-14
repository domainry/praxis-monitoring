package operatorstate

import (
	"testing"
	"time"
)

func TestManagementSecurityEventRejectsUnregisteredMethod(t *testing.T) {
	event := ManagementSecurityEvent{
		EventID:        "event-a",
		EndpointPolicy: "monitoring.overview.read",
		Method:         ManagementMethod("trace"),
		Reason:         "method_rejected",
		OccurredAt:     time.Unix(1, 0).UTC(),
	}
	if event.Validate() == nil {
		t.Fatal("unregistered management method must be rejected")
	}
}

func TestManagementSecurityEventAcceptsClosedMethod(t *testing.T) {
	event := ManagementSecurityEvent{
		EventID:        "event-a",
		EndpointPolicy: "monitoring.overview.read",
		Method:         ManagementMethodGet,
		Reason:         "method_rejected",
		OccurredAt:     time.Unix(1, 0).UTC(),
	}
	if err := event.Validate(); err != nil {
		t.Fatalf("closed management method was rejected: %v", err)
	}
}

func TestManagementSecurityEventRejectsPartialPrincipal(t *testing.T) {
	event := ManagementSecurityEvent{
		EventID:        "event-a",
		TenantID:       "tenant-a",
		EndpointPolicy: "monitoring.overview.read",
		Method:         ManagementMethodGet,
		Reason:         "permission_denied",
		OccurredAt:     time.Unix(1, 0).UTC(),
	}
	if event.Validate() == nil {
		t.Fatal("partial management principal must be rejected")
	}
}
