package scrapecredentials

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	"github.com/domainry/praxis-monitoring/internal/runtimebindings/monitoring/targets"
)

func TestRefresherPublishesOnlyOwnerPrivateRotatingCredential(t *testing.T) {
	directory := privateCredentialDirectory(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	issued := 0
	refresher, err := open(Config{TenantID: "tenant-platform", Directory: directory}, func(_ context.Context, tenantID, audience string, grants []serviceidentity.Grant) (issuedCredential, error) {
		issued++
		if tenantID != "tenant-platform" || audience != "praxis-console" || len(grants) != 1 || grants[0].Resource != "monitoring.metrics" || grants[0].Action != "read" {
			t.Fatalf("unexpected exchange tenant=%q audience=%q grants=%+v", tenantID, audience, grants)
		}
		return issuedCredential{bearer: "short-lived-token", expiresAt: now.Add(time.Minute)}, nil
	}, []targets.MetricCredentialTarget{{TargetID: "console", Audience: "praxis-console"}})
	if err != nil {
		t.Fatal(err)
	}
	defer refresher.Close()
	refresher.now = func() time.Time { return now }
	if err = refresher.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(directory, "console.token"))
	if err != nil || string(content) != "short-lived-token" {
		t.Fatalf("credential=%q err=%v", content, err)
	}
	info, err := os.Lstat(filepath.Join(directory, "console.token"))
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0o600 || linkCount(info) != 1 {
		t.Fatalf("unsafe credential file info=%+v err=%v", info, err)
	}
	if issued != 1 {
		t.Fatalf("issued=%d", issued)
	}
}

func TestRefresherRemovesExpiredCredentialWhenIdentityFails(t *testing.T) {
	directory := privateCredentialDirectory(t)
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	fail := false
	refresher, err := open(Config{TenantID: "tenant-platform", Directory: directory}, func(context.Context, string, string, []serviceidentity.Grant) (issuedCredential, error) {
		if fail {
			return issuedCredential{}, errors.New("identity unavailable with sensitive detail")
		}
		return issuedCredential{bearer: "short-lived-token", expiresAt: now.Add(40 * time.Second)}, nil
	}, []targets.MetricCredentialTarget{{TargetID: "console", Audience: "praxis-console"}})
	if err != nil {
		t.Fatal(err)
	}
	defer refresher.Close()
	refresher.now = func() time.Time { return now }
	if err = refresher.refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	fail = true
	now = now.Add(41 * time.Second)
	if err = refresher.refresh(t.Context()); err == nil || !errors.Is(selectPathError(filepath.Join(directory, "console.token")), os.ErrNotExist) {
		t.Fatalf("expired credential remained err=%v", err)
	}
}

func TestRefresherRejectsSymlinkDirectoryAndUnsafeTarget(t *testing.T) {
	parent := t.TempDir()
	realDirectory := filepath.Join(parent, "real")
	if err := os.Mkdir(realDirectory, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedDirectory := filepath.Join(parent, "linked")
	if err := os.Symlink(realDirectory, linkedDirectory); err != nil {
		t.Fatal(err)
	}
	issue := func(context.Context, string, string, []serviceidentity.Grant) (issuedCredential, error) {
		return issuedCredential{}, nil
	}
	if _, err := open(Config{TenantID: "tenant-platform", Directory: linkedDirectory}, issue, []targets.MetricCredentialTarget{{TargetID: "console", Audience: "praxis-console"}}); err == nil {
		t.Fatal("symlink credential directory accepted")
	}
	if _, err := open(Config{TenantID: "tenant-platform", Directory: realDirectory}, issue, []targets.MetricCredentialTarget{{TargetID: "../console", Audience: "praxis-console"}}); err == nil {
		t.Fatal("unsafe credential target accepted")
	}
}

func privateCredentialDirectory(t *testing.T) string {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "credentials")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	return directory
}

func selectPathError(path string) error {
	_, err := os.Lstat(path)
	return err
}
