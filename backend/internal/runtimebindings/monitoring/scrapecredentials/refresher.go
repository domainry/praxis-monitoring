package scrapecredentials

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

const (
	refreshInterval = 10 * time.Second
	refreshMargin   = 30 * time.Second
)

var metricsGrant = []serviceidentity.Grant{{Resource: "monitoring.metrics", Action: "read"}}

type TokenIssuer interface {
	Token(context.Context, string, string, []serviceidentity.Grant) (serviceidentity.Token, error)
}

type issuedCredential struct {
	bearer    string
	expiresAt time.Time
}

type issueCredential func(context.Context, string, string, []serviceidentity.Grant) (issuedCredential, error)

type Config struct {
	TenantID  string
	Directory string
}

type credentialState struct {
	digest    [sha256.Size]byte
	expiresAt time.Time
}

type Refresher struct {
	root     *os.Root
	tenantID string
	targets  []targets.MetricCredentialTarget
	issue    issueCredential
	state    map[string]credentialState
	now      func() time.Time
	random   io.Reader
}

func Open(config Config, issuer TokenIssuer, configured []targets.MetricCredentialTarget) (*Refresher, error) {
	if issuer == nil {
		return nil, errors.New("scrape credential refresher configuration is invalid")
	}
	return open(config, func(ctx context.Context, tenantID, audience string, grants []serviceidentity.Grant) (issuedCredential, error) {
		token, err := issuer.Token(ctx, tenantID, audience, grants)
		if err != nil {
			return issuedCredential{}, err
		}
		return issuedCredential{bearer: token.Bearer(), expiresAt: token.ExpiresAt()}, nil
	}, configured)
}

func open(config Config, issue issueCredential, configured []targets.MetricCredentialTarget) (*Refresher, error) {
	config.TenantID = strings.TrimSpace(config.TenantID)
	config.Directory = strings.TrimSpace(config.Directory)
	if issue == nil || !stableIdentifier(config.TenantID) || config.Directory == "" || len(configured) == 0 || len(configured) > 64 {
		return nil, errors.New("scrape credential refresher configuration is invalid")
	}
	info, err := os.Lstat(config.Directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm() != 0o700 || !ownedByProcess(info) {
		return nil, errors.New("scrape credential directory is unsafe")
	}
	root, err := os.OpenRoot(config.Directory)
	if err != nil {
		return nil, errors.New("open scrape credential directory")
	}
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		_ = root.Close()
		return nil, errors.New("scrape credential directory changed")
	}
	seen := make(map[string]struct{}, len(configured))
	validated := make([]targets.MetricCredentialTarget, len(configured))
	copy(validated, configured)
	for _, current := range validated {
		if !stableIdentifier(current.TargetID) || !stableIdentifier(current.Audience) {
			_ = root.Close()
			return nil, errors.New("scrape credential target is invalid")
		}
		if _, duplicate := seen[current.TargetID]; duplicate {
			_ = root.Close()
			return nil, errors.New("scrape credential target is duplicated")
		}
		seen[current.TargetID] = struct{}{}
	}
	return &Refresher{
		root: root, tenantID: config.TenantID, targets: validated, issue: issue,
		state: make(map[string]credentialState, len(validated)), now: func() time.Time { return time.Now().UTC() }, random: rand.Reader,
	}, nil
}

func (refresher *Refresher) Run(ctx context.Context) error {
	if refresher == nil || ctx == nil {
		return errors.New("scrape credential refresher is unavailable")
	}
	if err := refresher.refresh(ctx); err != nil {
		return err
	}
	ticker := time.NewTicker(refreshInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			_ = refresher.refresh(ctx)
		}
	}
}

func (refresher *Refresher) Prime(ctx context.Context) error {
	if refresher == nil || ctx == nil {
		return errors.New("scrape credential refresher is unavailable")
	}
	return refresher.refresh(ctx)
}

func (refresher *Refresher) Close() error {
	if refresher == nil || refresher.root == nil {
		return nil
	}
	for _, current := range refresher.targets {
		_ = refresher.root.Remove(tokenFile(current.TargetID))
	}
	clear(refresher.state)
	return refresher.root.Close()
}

func (refresher *Refresher) refresh(ctx context.Context) error {
	now := refresher.now().UTC()
	if now.IsZero() {
		return errors.New("scrape credential clock is invalid")
	}
	failures := 0
	for _, current := range refresher.targets {
		known := refresher.state[current.TargetID]
		if known.expiresAt.After(now.Add(refreshMargin)) {
			continue
		}
		token, err := refresher.issue(ctx, refresher.tenantID, current.Audience, metricsGrant)
		if err != nil || token.bearer == "" || strings.TrimSpace(token.bearer) != token.bearer || strings.ContainsAny(token.bearer, " \t\r\n") ||
			!token.expiresAt.After(now.Add(5*time.Second)) || token.expiresAt.After(now.Add(5*time.Minute+30*time.Second)) {
			failures++
			if !known.expiresAt.After(now) {
				_ = refresher.root.Remove(tokenFile(current.TargetID))
				delete(refresher.state, current.TargetID)
			}
			continue
		}
		digest := sha256.Sum256([]byte(token.bearer))
		if digest != known.digest {
			payload := []byte(token.bearer)
			err = refresher.write(current.TargetID, payload)
			clear(payload)
			if err != nil {
				failures++
				continue
			}
		}
		refresher.state[current.TargetID] = credentialState{digest: digest, expiresAt: token.expiresAt.UTC()}
	}
	if failures > 0 {
		return errors.New("one or more scrape credentials are unavailable")
	}
	return nil
}

func (refresher *Refresher) write(targetID string, payload []byte) error {
	random := make([]byte, 12)
	if _, err := io.ReadFull(refresher.random, random); err != nil {
		return errors.New("create scrape credential temporary name")
	}
	temporary := targetID + ".tmp." + hex.EncodeToString(random)
	clear(random)
	file, err := refresher.root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return errors.New("create scrape credential")
	}
	cleanup := func() {
		_ = file.Close()
		_ = refresher.root.Remove(temporary)
	}
	if _, err = file.Write(payload); err != nil || file.Sync() != nil || file.Close() != nil {
		cleanup()
		return errors.New("write scrape credential")
	}
	if err = refresher.root.Rename(temporary, tokenFile(targetID)); err != nil {
		cleanup()
		return errors.New("publish scrape credential")
	}
	info, err := refresher.root.Lstat(tokenFile(targetID))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || !ownedByProcess(info) || linkCount(info) != 1 {
		_ = refresher.root.Remove(tokenFile(targetID))
		return errors.New("published scrape credential is unsafe")
	}
	directory, err := refresher.root.Open(".")
	if err != nil {
		return errors.New("open scrape credential directory for sync")
	}
	err = directory.Sync()
	_ = directory.Close()
	if err != nil {
		return errors.New("sync scrape credential directory")
	}
	return nil
}

func tokenFile(targetID string) string { return targetID + ".token" }

func stableIdentifier(value string) bool {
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

func ownedByProcess(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid()
}

func linkCount(info os.FileInfo) uint64 {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0
	}
	return uint64(stat.Nlink)
}
