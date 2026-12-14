package composition

import (
	"errors"
	"os"
	"strings"

	"github.com/domainry/praxis-monitoring/internal/composition/databasehost"
	"github.com/domainry/praxis-monitoring/internal/composition/identityclient"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/aidiagnosis"
	alertmanagerbindings "github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/alertmanager"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/grafanalinks"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/prometheuspipeline"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/scrapecredentials"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

type Options struct {
	Database                      databasehost.Config
	Identity                      identityclient.Config
	Targets                       targets.Config
	ExpertLinks                   grafanalinks.Config
	Alertmanager                  alertmanagerbindings.Config
	PrometheusPipeline            prometheuspipeline.Config
	AIDiagnosis                   aidiagnosis.Config
	ScrapeCredentials             scrapecredentials.Config
	BindHost                      string
	ManagementOrigins             []string
	WorkloadKeyID                 string
	WorkloadPrivateKeyFile        string
	ServiceIssuer                 string
	ServiceTrustBundleFile        string
	ScraperWorkloadKeyID          string
	ScraperWorkloadPrivateKeyFile string
}

func LoadOptions() (Options, error) {
	database, err := databasehost.ConfigFromEnvironment()
	if err != nil {
		return Options{}, err
	}
	identity, err := identityclient.ConfigFromEnvironment()
	if err != nil {
		return Options{}, err
	}
	targetConfig, err := targets.ConfigFromEnvironment()
	if err != nil {
		return Options{}, err
	}
	serviceIssuer := strings.TrimRight(strings.TrimSpace(os.Getenv("PRAXIS_IDENTITY_RUNTIME_ISSUER")), "/")
	if serviceIssuer == "" || serviceIssuer == strings.TrimRight(identity.Issuer, "/") {
		return Options{}, errors.New("Monitoring requires a workload Identity issuer distinct from the browser issuer")
	}
	return Options{
		Database:           database,
		Identity:           identity,
		Targets:            targetConfig,
		ExpertLinks:        grafanalinks.ConfigFromEnvironment(identity.Development),
		Alertmanager:       alertmanagerbindings.ConfigFromEnvironment(identity.Development),
		PrometheusPipeline: prometheuspipeline.ConfigFromEnvironment(identity.Development),
		AIDiagnosis:        aidiagnosis.ConfigFromEnvironment(identity.Development),
		ScrapeCredentials: scrapecredentials.Config{
			TenantID:  identity.CatalogTenantID,
			Directory: strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPE_CREDENTIALS_DIR")),
		},
		BindHost:                      environment("PRAXIS_MONITORING_BIND_HOST", "0.0.0.0"),
		ManagementOrigins:             managementAllowedOrigins(identity.Development),
		WorkloadKeyID:                 strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_WORKLOAD_KEY_ID")),
		WorkloadPrivateKeyFile:        strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_WORKLOAD_PRIVATE_KEY_FILE")),
		ServiceIssuer:                 serviceIssuer,
		ServiceTrustBundleFile:        strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_SERVICE_TRUST_BUNDLE_FILE")),
		ScraperWorkloadKeyID:          strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPER_WORKLOAD_KEY_ID")),
		ScraperWorkloadPrivateKeyFile: strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPER_WORKLOAD_PRIVATE_KEY_FILE")),
	}, nil
}

func environment(name, fallback string) string {
	value := strings.TrimSpace(os.Getenv(name))
	if value == "" {
		return fallback
	}
	return value
}

func managementAllowedOrigins(development bool) []string {
	raw := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_MANAGEMENT_ORIGINS"))
	if raw == "" && development {
		return []string{"http://localhost:5173"}
	}
	values := strings.Split(raw, ",")
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value = strings.TrimSpace(value); value != "" {
			result = append(result, value)
		}
	}
	return result
}
