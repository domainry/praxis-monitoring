package composition

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/scrapecredentials"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

func RunPrometheusScraperFromEnvironment() error {
	development := strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_DEVELOPMENT")), "true")
	endpoint := strings.TrimSpace(os.Getenv("IDENTITY_ENDPOINT"))
	tenantID := strings.TrimSpace(os.Getenv("PRAXIS_IDENTITY_CATALOG_TENANT_ID"))
	devHost := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_DEVELOPMENT_IDENTITY_HOST"))
	keyID := strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPER_WORKLOAD_KEY_ID"))
	privateKeyFile := strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPER_WORKLOAD_PRIVATE_KEY_FILE"))
	directory := strings.TrimSpace(os.Getenv("PRAXIS_PROMETHEUS_SCRAPE_CREDENTIALS_DIR"))
	targetConfig, err := targets.ConfigFromEnvironment()
	if err != nil {
		return err
	}
	issuer, err := serviceidentity.NewClient(serviceidentity.ClientConfig{
		Endpoint:        endpoint,
		ApplicationKey:  "praxis-prometheus-scraper",
		KeyID:           keyID,
		PrivateKeyFile:  privateKeyFile,
		Development:     development,
		DevelopmentHost: devHost,
	})
	if err != nil {
		return errors.New("open scrape workload identity")
	}
	collector, err := targets.Open(targetConfig, issuer)
	if err != nil {
		return err
	}
	metricTargets := collector.MetricCredentialTargets()
	hasSelf := false
	for _, mt := range metricTargets {
		if mt.TargetID == "monitoring" {
			hasSelf = true
			break
		}
	}
	if !hasSelf {
		metricTargets = append(metricTargets, targets.MetricCredentialTarget{
			TargetID: "monitoring",
			Audience: "praxis-monitoring",
		})
	}
	if len(metricTargets) == 0 {
		return errors.New("no prometheus metrics targets configured")
	}
	refresher, err := scrapecredentials.Open(scrapecredentials.Config{
		TenantID:  tenantID,
		Directory: directory,
	}, issuer, metricTargets)
	if err != nil {
		return err
	}
	defer func() {
		_ = refresher.Close()
	}()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	primeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
	err = refresher.Prime(primeCtx)
	cancel()
	if err != nil {
		return err
	}
	return refresher.Run(ctx)
}
