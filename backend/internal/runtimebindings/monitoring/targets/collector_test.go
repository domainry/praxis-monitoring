package targets

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	monitoringcontract "github.com/domainry/domainry-monitoring-sdk/contract"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
)

type inertTokenIssuer struct{}

func (inertTokenIssuer) Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error) {
	return serviceidentity.Token{}, nil
}

func TestValidateEndpointAcceptsCanonicalSourceOwnerRoot(t *testing.T) {
	for _, endpoint := range []string{
		"https://console.example.com",
		"https://console.example.com/",
		"https://console.example.com/console",
	} {
		if _, err := validateEndpoint(endpoint, false, "public"); err != nil {
			t.Fatalf("endpoint %q rejected: %v", endpoint, err)
		}
	}
}

func TestValidateEndpointRejectsPathConfusion(t *testing.T) {
	for _, endpoint := range []string{
		"https://console.example.com/console/",
		"https://console.example.com/console/internal",
		"https://console.example.com/%63onsole",
		"https://console.example.com/..",
		"https://console.example.com/console?target=secret",
		"https://console.example.com/console#snapshot",
		"https://console.example.com/Console",
	} {
		if _, err := validateEndpoint(endpoint, false, "public"); err == nil {
			t.Fatalf("unsafe endpoint %q accepted", endpoint)
		}
	}
}

func TestValidateEndpointAllowsPlainHTTPOnlyForExplicitDevelopmentScope(t *testing.T) {
	if _, err := validateEndpoint("http://console:31800/console", true, "private_service_development"); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		development bool
		scope       string
	}{
		{development: false, scope: "private_service_development"},
		{development: true, scope: "private_service"},
		{development: true, scope: "public"},
	} {
		if _, err := validateEndpoint("http://console:31800/console", test.development, test.scope); err == nil {
			t.Fatalf("plain HTTP accepted with development=%t scope=%q", test.development, test.scope)
		}
	}
}

func TestOpenRequiresExplicitMetricsDecision(t *testing.T) {
	path := writeTargetsFile(t, `{"targets":[{"target_id":"console","endpoint":"https://console.example.com/console","audience":"praxis-console","network_scope":"public"}]}`)
	if _, err := Open(Config{TargetsFile: path}, inertTokenIssuer{}); err == nil {
		t.Fatal("target without explicit metrics_enabled accepted")
	}
}

func TestMetricCredentialTargetsOnlyReturnsExplicitlyEnabledTargets(t *testing.T) {
	path := writeTargetsFile(t, `{"targets":[{"target_id":"console","endpoint":"https://console.example.com/console","audience":"praxis-console","network_scope":"public","metrics_enabled":true},{"target_id":"identity","endpoint":"https://identity.example.com","audience":"praxis-identity","network_scope":"public","metrics_enabled":false}]}`)
	collector, err := Open(Config{TargetsFile: path}, inertTokenIssuer{})
	if err != nil {
		t.Fatal(err)
	}
	targets := collector.MetricCredentialTargets()
	if len(targets) != 1 || targets[0].TargetID != "console" || targets[0].Audience != "praxis-console" {
		t.Fatalf("unexpected metric credential targets: %+v", targets)
	}
}

func writeTargetsFile(t *testing.T, content string) string {
	t.Helper()
	directory := t.TempDir()
	path := filepath.Join(directory, "targets.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProjectEnvelopePreservesCapacityRatesAndQueueFlowFields(t *testing.T) {
	now := time.Date(2026, time.December, 14, 5, 30, 0, 0, time.UTC)
	descriptor := monitoringcontract.SealOwnerDescriptor(monitoringcontract.OwnerDescriptor{
		Owner: "relay", Module: "praxis_relay", Service: "praxis_relay", Topology: "saas", FreshnessSeconds: 30,
		CapacityKeys:   []string{"relay.active_connections", "relay.tunnels"},
		QueueKeys:      []string{"relay.node_outbound"},
		DependencyKeys: []string{},
		SLOKeys:        []string{},
		ControlKeys:    []string{},
	})
	envelope := monitoringcontract.ObservationEnvelope{
		ContractVersion: monitoringcontract.Version,
		ObservedAt:      now,
		RuntimeID:       "praxis_relay_global",
		Identity:        monitoringcontract.Identity{ServiceName: "praxis_relay", ServiceVersion: "0.1.0"},
		Owners: []monitoringcontract.OwnerObservation{
			{
				Descriptor: descriptor,
				ObservedAt: now,
				Status:     monitoringcontract.OwnerStatusDegraded,
				Capacities: []monitoringcontract.CapacityObservation{
					{
						Key: "relay.active_connections", Owner: "relay", ResourceKind: "relay_connection",
						Meta:             monitoringcontract.UnknownMeta("relay_memory", "connections", "capacity_limit_not_observed"),
						State:            monitoringcontract.CapacityStateUnknown,
						ThresholdProfile: "relay_connection_limit",
					},
					monitoringcontract.CapacityObservation{
						Key: "relay.tunnels", Owner: "relay", ResourceKind: "node_tunnel",
						Meta:             monitoringcontract.AvailableMeta(now, "relay_memory", "tunnels", 0),
						Current:          monitoringcontract.Number(10),
						ConfiguredLimit:  monitoringcontract.Number(100),
						ArrivalRate:      monitoringcontract.Number(6),
						CompletionRate:   monitoringcontract.Number(1),
						State:            monitoringcontract.CapacityStateNormal,
						ThresholdProfile: "relay_tunnel_limit",
					}.Normalize(),
				},
				Queues: []monitoringcontract.QueueObservation{
					{
						Key: "relay.node_outbound", Owner: "relay",
						Meta:             monitoringcontract.AvailableMeta(now, "relay_channels", "messages", 300),
						Depth:            monitoringcontract.Number(12),
						OldestAgeSeconds: monitoringcontract.Number(15),
						ArrivalRate:      monitoringcontract.Number(2),
						CompletionRate:   monitoringcontract.Number(5),
						DrainETASeconds:  monitoringcontract.Number(4),
						CapacityKey:      "relay.tunnels",
						State:            monitoringcontract.QueueStateConverging,
					},
				},
				Dependencies: []monitoringcontract.DependencyObservation{},
				SLOInputs:    []monitoringcontract.SLOInput{},
				Controls:     []monitoringcontract.ControlDescriptor{},
			},
		},
		Errors: []monitoringcontract.CollectionError{},
	}
	raw, err := json.Marshal(envelope)
	if err != nil {
		t.Fatal(err)
	}
	var decoded monitoringcontract.ObservationEnvelope
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if err := decoded.Validate(); err != nil {
		t.Fatal(err)
	}
	projected := projectEnvelope(decoded)
	if len(projected.Owners) != 1 || len(projected.Owners[0].Capacities) != 2 || len(projected.Owners[0].Queues) != 1 {
		t.Fatalf("unexpected projected envelope: %+v", projected)
	}
	unknownCap := projected.Owners[0].Capacities[0]
	if unknownCap.Meta.Availability != "unknown" || unknownCap.Current != nil || unknownCap.ConfiguredLimit != nil || unknownCap.ExhaustionETASeconds != nil {
		t.Fatalf("unknown capacity was altered: %+v", unknownCap)
	}
	tunnelsCap := projected.Owners[0].Capacities[1]
	if tunnelsCap.NetGrowthRate == nil || *tunnelsCap.NetGrowthRate != 5 || tunnelsCap.ExhaustionETASeconds == nil || *tunnelsCap.ExhaustionETASeconds != 18 {
		t.Fatalf("capacity rate/ETA not preserved: %+v", tunnelsCap)
	}
	queue := projected.Owners[0].Queues[0]
	if queue.Depth == nil || *queue.Depth != 12 || queue.OldestAgeSeconds == nil || *queue.OldestAgeSeconds != 15 || queue.DrainETASeconds == nil || *queue.DrainETASeconds != 4 || queue.CapacityKey != "relay.tunnels" {
		t.Fatalf("queue flow fields not preserved: %+v", queue)
	}
}
