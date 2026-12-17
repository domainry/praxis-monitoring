package aidiagnosis

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPublishedGateway(t *testing.T) {
	pub, key, _ := ed25519.GenerateKey(nil)
	raw, _ := x509.MarshalPKCS8PrivateKey(key)
	dir := t.TempDir()
	binding := gatewayBinding{"tenant", "ws", "primary", "v1", "runtime-token", string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: raw}))}
	save := func() {
		data, _ := json.Marshal(binding)
		if err := os.WriteFile(filepath.Join(dir, "tenant.json"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	save()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		proof := strings.Split(r.Header.Get("DPoP"), ".")
		if len(proof) != 3 {
			t.Error("missing proof")
			return
		}
		claims, err := base64.RawURLEncoding.DecodeString(proof[1])
		var payload struct {
			Target string `json:"htu"`
		}
		if err != nil || json.Unmarshal(claims, &payload) != nil || payload.Target != "https://model.example.com"+r.URL.Path {
			t.Error("proof did not use the canonical public URI")
		}
		sig, _ := base64.RawURLEncoding.DecodeString(proof[2])
		if !ed25519.Verify(pub, []byte(proof[0]+"."+proof[1]), sig) || r.URL.Path != "/api/llm/routes/primary/v1/chat/completions" || r.Header.Get("Authorization") != "DPoP runtime-token" || r.Header.Get("X-Praxis-Workspace-ID") != "ws" || strings.Contains(string(b), "runtime-token") || !strings.Contains(string(b), "error_ratio") {
			t.Error("invalid gateway request")
		}
		content := `{"classification":"inference","advisory_only":true,"summary":"数据库依赖疑似不可用","confidence":0.7,"evidence_codes":["runtime.database"],"suggested_steps":["检查依赖健康状态"]}`
		if r.Header.Get("X-Praxis-Route-Revision") == "v2" {
			content = strings.ReplaceAll(content, "runtime.database", "invented")
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": content}}}})
	}))
	defer server.Close()
	c, err := Open(Config{Development: true, Enabled: true, RuntimeDir: dir, GatewayPublicOrigin: "https://model.example.com:443/", NetworkScope: "loopback_development", Endpoint: server.URL}, nil)
	if err != nil {
		t.Fatal(err)
	}
	call := func(tenant string) domain.AIDiagnosisResult {
		return c.Diagnose(context.Background(), tenant, sampleEvidence("dependency.unavailable", "runtime.database"), time.Now())
	}
	if a := call("tenant"); a.Status != domain.AIDiagnosisAvailable || a.Advisory.Model != "primary" {
		t.Fatal(a)
	}
	if call("other").Status != domain.AIDiagnosisUnavailable {
		t.Fatal("tenant isolation")
	}
	binding.Revision = "v2"
	save()
	if a := call("tenant"); a.Status != domain.AIDiagnosisQuarantined {
		t.Fatal(a)
	}
}

func TestInvalidDiagnosisGatewayOrigins(t *testing.T) {
	for _, origin := range []string{"http://model.example.com", "https://user@model.example.com", "https://model.example.com/other", "https://model.example.com?x=1", "https://model.example.com#fragment", "https://model.example.com:8080"} {
		_, err := Open(Config{Enabled: true, Development: true, NetworkScope: "loopback_development", RuntimeDir: t.TempDir(), Endpoint: "http://127.0.0.1:31940", GatewayPublicOrigin: origin}, nil)
		if err == nil {
			t.Errorf("accepted invalid origin %q", origin)
		}
	}
}

func TestLocalModelDiagnosis(t *testing.T) {
	dir := os.Getenv("PRAXIS_LOCAL_MODEL_TEST_DIR")
	if dir == "" {
		t.Skip("run scripts/test-model-postgres.sh")
	}
	c, err := Open(Config{Development: true, Enabled: true, RuntimeDir: filepath.Join(dir, "alert-analysis"), GatewayPublicOrigin: "https://gateway.example.test", NetworkScope: "loopback_development", Endpoint: os.Getenv("PRAXIS_LLM_GATEWAY_URL"), Timeout: 10 * time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ev := sampleEvidence("dependency.unavailable", "runtime.database")
	r := c.Diagnose(t.Context(), "org", ev, time.Now())
	if r.Status != domain.AIDiagnosisAvailable || r.Advisory.Model != "alert-analysis" || len(r.Advisory.EvidenceCodes) == 0 || len(r.Advisory.SuggestedSteps) == 0 || r.Advisory.Summary == "" {
		t.Fatalf("diagnosis status=%s reason=%s", r.Status, r.Reason)
	}
	t.Logf("summary=%s actions=%v evidence=%v", r.Advisory.Summary, r.Advisory.SuggestedSteps, r.Advisory.EvidenceCodes)
	if c.Diagnose(t.Context(), "not-org", ev, time.Now()).Status != domain.AIDiagnosisUnavailable {
		t.Fatal("tenant isolation")
	}
}
