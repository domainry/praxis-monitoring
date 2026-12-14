package composition

import "testing"

func TestLoadOptionsSeparatesWorkloadAndBrowserIssuers(t *testing.T) {
	t.Setenv("DATABASE_DRIVER", "postgres")
	t.Setenv("DATABASE_DSN", "postgresql://localhost/monitoring")
	t.Setenv("APP_DB_PATH", "")
	t.Setenv("IDENTITY_ENDPOINT", "https://identity.example.test")
	t.Setenv("IDENTITY_ISSUER", "https://identity.example.test")
	t.Setenv("PRAXIS_IDENTITY_CATALOG_TENANT_ID", "tenant-test")
	t.Setenv("IDENTITY_BROWSER_APPLICATION_CREDENTIAL", "test-credential")
	t.Setenv("IDENTITY_BROWSER_APPLICATION_CREDENTIAL_FILE", "")
	t.Setenv("IDENTITY_SERVICE_ACCESS_TOKEN", "")
	t.Setenv("IDENTITY_TENANT_ID", "")
	t.Setenv("PRAXIS_MONITORING_DEVELOPMENT", "false")
	t.Setenv("PRAXIS_MONITORING_DEVELOPMENT_IDENTITY_HOST", "")

	for _, issuer := range []string{"", "https://identity.example.test/"} {
		t.Setenv("PRAXIS_IDENTITY_RUNTIME_ISSUER", issuer)
		if _, err := LoadOptions(); err == nil {
			t.Fatalf("accepted invalid workload issuer %q", issuer)
		}
	}
	t.Setenv("PRAXIS_IDENTITY_RUNTIME_ISSUER", "https://identity.example.test/runtime/")
	options, err := LoadOptions()
	if err != nil {
		t.Fatal(err)
	}
	if options.ServiceIssuer != "https://identity.example.test/runtime" || options.Identity.Issuer != "https://identity.example.test" {
		t.Fatal("wrong issuer assigned to browser or workload verification")
	}
}
