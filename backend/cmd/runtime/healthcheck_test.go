package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestRunHealthcheck(t *testing.T) {
	okServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ready":
			w.WriteHeader(http.StatusOK)
		case "/nocontent":
			w.WriteHeader(http.StatusNoContent)
		case "/redirect":
			http.Redirect(w, r, "http://127.0.0.1/ready", http.StatusFound)
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer okServer.Close()

	if err := runHealthcheck(okServer.URL + "/ready"); err != nil {
		t.Fatalf("expected 200 to succeed, got %v", err)
	}
	if err := runHealthcheck(okServer.URL + "/nocontent"); err != nil {
		t.Fatalf("expected 204 to succeed, got %v", err)
	}
	if err := runHealthcheck(okServer.URL + "/unavailable"); err == nil {
		t.Fatalf("expected 503 to fail")
	}
	if err := runHealthcheck(okServer.URL + "/redirect"); err == nil {
		t.Fatalf("expected redirect to fail")
	}
	for _, rejected := range []string{
		"https://127.0.0.1:31951/ready",
		"http://169.254.169.254/latest/meta-data/",
		"http://example.com/ready",
		"http://127.0.0.1@example.com/ready",
		"file:///etc/passwd",
		"://bad-url",
	} {
		if err := runHealthcheck(rejected); err == nil {
			t.Fatalf("expected %q to be rejected", rejected)
		}
	}
}

func TestRunHelperPrepareAndCheckNonEmpty(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "rules.yaml")
	dstDir := filepath.Join(root, "rules")
	dst := filepath.Join(dstDir, "praxis-monitoring-rules.yaml")
	if err := os.WriteFile(src, []byte("groups: []\n"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}

	handled, err := runHelperArgs([]string{
		"--prepare-dir", dstDir + ":0755",
		"--prepare-file", src + ":" + dst + ":0444",
	})
	if !handled || err != nil {
		t.Fatalf("expected prepare helpers to succeed, got handled=%v err=%v", handled, err)
	}

	// Verify re-running over a 0444 read-only destination succeeds atomically.
	handled, err = runHelperArgs([]string{
		"--prepare-file", src + ":" + dst + ":0444",
	})
	if !handled || err != nil {
		t.Fatalf("expected idempotent prepare-file over 0444 dst to succeed, got handled=%v err=%v", handled, err)
	}

	if handled, err := runHelperArgs([]string{"--check-nonempty", dst}); !handled || err != nil {
		t.Fatalf("expected non-empty file check to succeed, got handled=%v err=%v", handled, err)
	}

	emptyFile := filepath.Join(root, "empty.token")
	if err := os.WriteFile(emptyFile, nil, 0o600); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	if handled, err := runHelperArgs([]string{"--check-nonempty", dst, emptyFile}); !handled || err == nil {
		t.Fatalf("expected empty file to fail --check-nonempty")
	}
	if handled, err := runHelperArgs([]string{"--check-nonempty"}); !handled || err == nil {
		t.Fatalf("expected missing args to fail --check-nonempty")
	}
}
