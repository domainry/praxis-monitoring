package targets

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	monitoringcontract "github.com/domainry/domainry-monitoring-sdk/contract"
	monitoringremote "github.com/domainry/domainry-monitoring-sdk/remote"
	identitysecurefile "github.com/domainry/praxis-identity-sdk/securefile"
	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/netpolicy"
)

const maximumTargetConfigBytes = 256 << 10

const (
	maximumTargets       = 64
	maximumSnapshotBytes = 512 << 10
)

type Config struct {
	Development bool
	TargetsFile string
	Timeout     time.Duration
	Concurrency int
}

type targetDocument struct {
	Targets []targetConfig `json:"targets"`
}

type targetConfig struct {
	TargetID       string `json:"target_id"`
	Endpoint       string `json:"endpoint"`
	Audience       string `json:"audience"`
	NetworkScope   string `json:"network_scope"`
	MetricsEnabled *bool  `json:"metrics_enabled"`
}

type target struct {
	id             string
	endpoint       *url.URL
	audience       string
	networkScope   string
	metricsEnabled bool
	httpClient     *http.Client
}

type MetricCredentialTarget struct {
	TargetID string
	Audience string
}

type TokenIssuer interface {
	Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error)
}

type Collector struct {
	targets           []target
	concurrency       int
	issuer            TokenIssuer
	timeout           time.Duration
	lastCollectedAtMS atomic.Int64
	lastFailureCount  atomic.Int64
}

type Stats struct {
	ConfiguredTargets int
	LastCollectedAt   time.Time
	LastFailureCount  int
}

func Open(config Config, issuer TokenIssuer) (*Collector, error) {
	if strings.TrimSpace(config.TargetsFile) == "" {
		return &Collector{concurrency: 1, issuer: issuer, timeout: 8 * time.Second}, nil
	}
	if issuer == nil {
		return nil, errors.New("Monitoring target service identity is required")
	}
	timeout := config.Timeout
	if timeout <= 0 || timeout > 30*time.Second {
		timeout = 8 * time.Second
	}
	concurrency := config.Concurrency
	if concurrency <= 0 || concurrency > 16 {
		concurrency = 4
	}
	payload, err := identitysecurefile.Read(config.TargetsFile, identitysecurefile.Policy{
		Label: "Praxis Monitoring target registry", Maximum: maximumTargetConfigBytes,
	})
	if err != nil {
		return nil, errors.New("read Monitoring target registry")
	}
	defer clear(payload)
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var document targetDocument
	if err = decoder.Decode(&document); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) || len(document.Targets) > maximumTargets {
		return nil, errors.New("Monitoring target registry is invalid")
	}
	seen := make(map[string]struct{}, len(document.Targets))
	result := make([]target, 0, len(document.Targets))
	for _, configured := range document.Targets {
		configured.TargetID = strings.TrimSpace(configured.TargetID)
		if !stableTargetID(configured.TargetID) {
			return nil, errors.New("Monitoring target identity is invalid")
		}
		if _, duplicate := seen[configured.TargetID]; duplicate {
			return nil, errors.New("Monitoring target identity is duplicated")
		}
		seen[configured.TargetID] = struct{}{}
		configured.Audience = strings.TrimSpace(configured.Audience)
		configured.NetworkScope = strings.TrimSpace(configured.NetworkScope)
		if !stableTargetID(configured.Audience) || configured.MetricsEnabled == nil || configured.NetworkScope != "public" && configured.NetworkScope != "private_service" &&
			configured.NetworkScope != "private_service_development" && configured.NetworkScope != "loopback_development" {
			return nil, errors.New("Monitoring target security scope is invalid")
		}
		endpoint, err := validateEndpoint(configured.Endpoint, config.Development, configured.NetworkScope)
		if err != nil {
			return nil, err
		}
		httpClient, err := directHTTPClient(endpoint, timeout, config.Development, configured.NetworkScope)
		if err != nil {
			return nil, err
		}
		result = append(result, target{
			id: configured.TargetID, endpoint: endpoint, audience: configured.Audience,
			networkScope: configured.NetworkScope, metricsEnabled: *configured.MetricsEnabled, httpClient: httpClient,
		})
	}
	sort.Slice(result, func(left, right int) bool { return result[left].id < result[right].id })
	return &Collector{targets: result, concurrency: concurrency, issuer: issuer, timeout: timeout}, nil
}

func (collector *Collector) MetricCredentialTargets() []MetricCredentialTarget {
	if collector == nil {
		return nil
	}
	result := make([]MetricCredentialTarget, 0, len(collector.targets))
	for _, current := range collector.targets {
		if current.metricsEnabled {
			result = append(result, MetricCredentialTarget{TargetID: current.id, Audience: current.audience})
		}
	}
	return result
}

func (collector *Collector) Collect(ctx context.Context, tenantID string) []domain.TargetSnapshot {
	if collector == nil || ctx == nil || !stableTargetID(tenantID) {
		return nil
	}
	if len(collector.targets) == 0 {
		return []domain.TargetSnapshot{{TargetID: "target_registry", CollectedAt: time.Now().UTC(), FailureCode: "targets.not_configured"}}
	}
	result := make([]domain.TargetSnapshot, len(collector.targets))
	semaphore := make(chan struct{}, collector.concurrency)
	var group sync.WaitGroup
	for index, current := range collector.targets {
		index, current := index, current
		group.Add(1)
		go func() {
			defer group.Done()
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				result[index] = domain.TargetSnapshot{TargetID: current.id, CollectedAt: time.Now().UTC(), FailureCode: "target.cancelled"}
				return
			}
			collectedAt := time.Now().UTC()
			token, err := collector.issuer.Token(ctx, tenantID, current.audience, []serviceidentity.Grant{{Resource: "monitoring.snapshot", Action: "read"}})
			if err != nil {
				result[index] = domain.TargetSnapshot{TargetID: current.id, CollectedAt: collectedAt, FailureCode: "target.identity_unavailable"}
				return
			}
			client, err := monitoringremote.NewClient(monitoringremote.Config{
				Endpoint: current.endpoint.String(), Token: token.Bearer(), Timeout: collector.timeout, MaxResponseBytes: maximumSnapshotBytes, Client: current.httpClient,
			})
			if err != nil {
				result[index] = domain.TargetSnapshot{TargetID: current.id, CollectedAt: collectedAt, FailureCode: "target.configuration_invalid"}
				return
			}
			envelope, err := client.Snapshot(ctx)
			if err != nil {
				result[index] = domain.TargetSnapshot{TargetID: current.id, CollectedAt: collectedAt, FailureCode: "target.unavailable"}
				return
			}
			result[index] = domain.TargetSnapshot{TargetID: current.id, CollectedAt: collectedAt, Envelope: projectEnvelope(envelope)}
		}()
	}
	group.Wait()
	failures := 0
	for _, snapshot := range result {
		if snapshot.FailureCode != "" {
			failures++
		}
	}
	collector.lastCollectedAtMS.Store(time.Now().UTC().UnixMilli())
	collector.lastFailureCount.Store(int64(failures))
	return result
}

func projectEnvelope(envelope monitoringcontract.ObservationEnvelope) domain.ObservationEnvelope {
	result := domain.ObservationEnvelope{
		Owners: make([]domain.OwnerObservation, 0, len(envelope.Owners)),
		Errors: make([]domain.CollectionError, 0, len(envelope.Errors)),
	}
	for _, problem := range envelope.Errors {
		result.Errors = append(result.Errors, domain.CollectionError{Owner: problem.Owner, Code: problem.Code})
	}
	for _, owner := range envelope.Owners {
		projected := domain.OwnerObservation{
			Descriptor: domain.OwnerDescriptor{
				Owner: owner.Descriptor.Owner, Module: owner.Descriptor.Module, Service: owner.Descriptor.Service,
				FreshnessSeconds: owner.Descriptor.FreshnessSeconds,
			},
			ObservedAt: owner.ObservedAt, Status: domain.OwnerStatus(owner.Status),
			Capacities:   make([]domain.CapacityObservation, 0, len(owner.Capacities)),
			Queues:       make([]domain.QueueObservation, 0, len(owner.Queues)),
			Dependencies: make([]domain.DependencyObservation, 0, len(owner.Dependencies)),
			SLOInputs:    make([]domain.SLOInput, 0, len(owner.SLOInputs)),
		}
		for _, value := range owner.Capacities {
			projected.Capacities = append(projected.Capacities, domain.CapacityObservation{
				Key: value.Key, Owner: value.Owner, ResourceKind: value.ResourceKind, Meta: projectSignalMeta(value.Meta),
				Current: value.Current, ConfiguredLimit: value.ConfiguredLimit, EffectiveLimit: value.EffectiveLimit,
				Reserved: value.Reserved, Headroom: value.Headroom, UtilizationRatio: value.UtilizationRatio,
				ArrivalRate: value.ArrivalRate, CompletionRate: value.CompletionRate, NetGrowthRate: value.NetGrowthRate,
				Backlog: value.Backlog, OldestAgeSeconds: value.OldestAgeSeconds, WaitCountTotal: value.WaitCountTotal,
				WaitDurationTotal: value.WaitDurationTotal, DrainETASeconds: value.DrainETASeconds,
				ExhaustionETASeconds: value.ExhaustionETASeconds, State: domain.CapacityState(value.State),
				ThresholdProfile: value.ThresholdProfile,
			})
		}
		for _, value := range owner.Queues {
			projected.Queues = append(projected.Queues, domain.QueueObservation{
				Key: value.Key, Owner: value.Owner, Meta: projectSignalMeta(value.Meta), Depth: value.Depth,
				OldestAgeSeconds: value.OldestAgeSeconds, ArrivalRate: value.ArrivalRate, CompletionRate: value.CompletionRate,
				DrainETASeconds: value.DrainETASeconds, CapacityKey: value.CapacityKey, State: domain.QueueState(value.State),
			})
		}
		for _, value := range owner.Dependencies {
			projected.Dependencies = append(projected.Dependencies, domain.DependencyObservation{
				Key: value.Key, Owner: value.Owner, Kind: value.Kind, Required: value.Required, Meta: projectSignalMeta(value.Meta),
				State: domain.DependencyState(value.State), LatencySeconds: value.LatencySeconds, ErrorRatio: value.ErrorRatio,
			})
		}
		for _, value := range owner.SLOInputs {
			projected.SLOInputs = append(projected.SLOInputs, domain.SLOInput{
				Key: value.Key, Owner: value.Owner, Meta: projectSignalMeta(value.Meta), Objective: value.Objective,
				Total: value.Total, Good: value.Good, Bad: value.Bad,
			})
		}
		result.Owners = append(result.Owners, projected)
	}
	return result
}

func projectSignalMeta(value monitoringcontract.SignalMeta) domain.SignalMeta {
	return domain.SignalMeta{
		Availability: domain.Availability(value.Availability), Known: value.Known, Stale: value.Stale,
		ObservedAt: value.ObservedAt, Source: value.Source, Unit: value.Unit,
		WindowSeconds: value.WindowSeconds, ErrorCode: value.ErrorCode,
	}
}

func (collector *Collector) Stats() Stats {
	if collector == nil {
		return Stats{}
	}
	value := Stats{ConfiguredTargets: len(collector.targets), LastFailureCount: int(collector.lastFailureCount.Load())}
	if milliseconds := collector.lastCollectedAtMS.Load(); milliseconds > 0 {
		value.LastCollectedAt = time.UnixMilli(milliseconds).UTC()
	}
	return value
}

func validateEndpoint(raw string, development bool, networkScope string) (*url.URL, error) {
	value, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || value.Host == "" || value.User != nil || value.RawQuery != "" || value.Fragment != "" || value.RawPath != "" || !validSourceOwnerRoot(value.Path) {
		return nil, errors.New("Monitoring target endpoint is invalid")
	}
	host := strings.ToLower(strings.TrimSuffix(value.Hostname(), "."))
	loopback := host == "localhost" || host == "127.0.0.1" || host == "::1"
	developmentHTTP := development && value.Scheme == "http" &&
		(networkScope == "loopback_development" && loopback || networkScope == "private_service_development" && !loopback)
	if value.Scheme != "https" && !developmentHTTP {
		return nil, errors.New("Monitoring target endpoint must use HTTPS")
	}
	if networkScope == "loopback_development" && (!development || !loopback) ||
		networkScope == "private_service_development" && (!development || loopback) ||
		loopback && networkScope != "loopback_development" {
		return nil, errors.New("loopback Monitoring target requires development mode")
	}
	return value, nil
}

func validSourceOwnerRoot(value string) bool {
	if value == "" || value == "/" {
		return true
	}
	if len(value) < 2 || value[0] != '/' || strings.Contains(value[1:], "/") {
		return false
	}
	return stableTargetID(value[1:])
}

func directHTTPClient(endpoint *url.URL, timeout time.Duration, development bool, networkScope string) (*http.Client, error) {
	host := endpoint.Hostname()
	port := endpoint.Port()
	if port == "" {
		if endpoint.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			addressHost, addressPort, err := net.SplitHostPort(address)
			if err != nil || !strings.EqualFold(strings.TrimSuffix(addressHost, "."), host) || addressPort != port {
				return nil, errors.New("Monitoring target destination changed")
			}
			addresses, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, errors.New("resolve Monitoring target")
			}
			for _, address := range addresses {
				resolved := address.Unmap()
				if !allowedAddress(resolved, development, networkScope) {
					continue
				}
				connection, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(resolved.String(), port))
				if dialErr == nil {
					return connection, nil
				}
			}
			return nil, errors.New("Monitoring target has no allowed address")
		},
		ForceAttemptHTTP2: true, MaxConnsPerHost: 16, MaxIdleConnsPerHost: 8, IdleConnTimeout: time.Minute,
		TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: timeout, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}
	return &http.Client{Transport: transport, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func allowedAddress(address netip.Addr, development bool, networkScope string) bool {
	address = address.Unmap()
	if netpolicy.IsAlwaysForbidden(address) {
		return false
	}
	if address.IsLoopback() {
		return development && networkScope == "loopback_development"
	}
	if address.IsPrivate() {
		return networkScope == "private_service" || development && networkScope == "private_service_development"
	}
	return networkScope == "public"
}

func stableTargetID(value string) bool {
	if value == "" || len(value) > 191 || value[0] < 'a' || value[0] > 'z' {
		return false
	}
	for _, current := range value {
		if current >= 'a' && current <= 'z' || current >= '0' && current <= '9' || current == '.' || current == '_' || current == '-' {
			continue
		}
		return false
	}
	return true
}

func ConfigFromEnvironment() (Config, error) {
	development := strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_DEVELOPMENT")), "true")
	return Config{Development: development, TargetsFile: strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_TARGETS_FILE")), Timeout: 8 * time.Second, Concurrency: 4}, nil
}
