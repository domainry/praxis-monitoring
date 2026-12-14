package monitoring

import (
	"crypto/ed25519"
	"crypto/rand"
	"testing"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
)

func TestPermissionUsageRegistryCoversMonitoringDefinitions(t *testing.T) {
	public, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	verifier, err := serviceidentity.NewVerifier("https://identity.example.test/runtime", map[string]ed25519.PublicKey{"key-monitoring": public})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := NewPermissionUsageRoutes(verifier, "tenant-catalog"); err != nil {
		t.Fatal(err)
	}
}
