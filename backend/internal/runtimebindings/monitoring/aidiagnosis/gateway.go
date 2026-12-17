package aidiagnosis

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

type gatewayBinding struct {
	Tenant    string `json:"tenant_id"`
	Workspace string `json:"workspace_id"`
	Route     string `json:"route_key"`
	Revision  string `json:"route_revision"`
	Access    string `json:"access_token"`
	Key       string `json:"private_key_pem"`
}

var bindingID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9_.-]{0,63}$`)
var errBinding = errors.New("monitoring gateway binding unavailable")

func (c *Client) binding(tenant string) (gatewayBinding, error) {
	var b gatewayBinding
	if !tenantIDPattern.MatchString(tenant) {
		return b, errBinding
	}
	data, err := os.ReadFile(filepath.Join(c.runtimeDir, tenant+".json"))
	if err != nil {
		return b, errBinding
	}
	defer clear(data)
	if json.Unmarshal(data, &b) != nil || b.Tenant != tenant || !bindingID.MatchString(b.Route) || !bindingID.MatchString(b.Revision) || !bindingID.MatchString(b.Workspace) || b.Access == "" || b.Key == "" {
		return gatewayBinding{}, errBinding
	}
	return b, nil
}

const instruction = `你是企业运维诊断助手。只能依据所给的结构化指标推断根因，保留原始故障级别，说明不确定性。仅返回 JSON，不要 Markdown。summary 中文不超过 300 字。evidence_codes 只能引用给出的 diagnosis_code 和 signal_key 的值。suggested_steps 按顺序给出三项具体动作，说明谁先处理什么、怎样修复、用哪些指标验证恢复。无样本不能推断故障，指标已恢复则建议复测而非变更，禁止泛泛要求自行排查，每项不超过 100 字，不要命令、链接或自动操作。格式 {"classification":"inference","advisory_only":true,"summary":"...","confidence":0.5,"evidence_codes":["..."],"suggested_steps":["..."]}`

func (c *Client) gatewayRequest(ctx context.Context, b gatewayBinding, evidence []byte) (*http.Request, error) {
	block, _ := pem.Decode([]byte(b.Key))
	if block == nil {
		return nil, errBinding
	}
	defer clear(block.Bytes)
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(ed25519.PrivateKey)
	if err != nil || !ok {
		return nil, errBinding
	}
	defer clear(key)
	path := "/api/llm/routes/" + b.Route + "/v1/chat/completions"
	body, err := json.Marshal(map[string]any{"model": b.Route, "max_tokens": 768, "messages": []map[string]string{{"role": "system", "content": instruction}, {"role": "user", "content": string(evidence)}}})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint.String()+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	enc := base64.RawURLEncoding.EncodeToString
	encode := func(v any) string { raw, _ := json.Marshal(v); return enc(raw) }
	header := encode(map[string]any{"typ": "dpop+jwt", "alg": "EdDSA", "jwk": map[string]string{"kty": "OKP", "crv": "Ed25519", "x": enc(key.Public().(ed25519.PublicKey))}})
	digest := sha256.Sum256([]byte(b.Access))
	claims := encode(map[string]any{"iat": time.Now().Unix(), "jti": rand.Text(), "htm": http.MethodPost, "htu": c.proofOrigin + path, "ath": enc(digest[:])})
	signed := header + "." + claims
	req.Header.Set("DPoP", signed+"."+enc(ed25519.Sign(key, []byte(signed))))
	req.Header.Set("Authorization", "DPoP "+b.Access)
	req.Header.Set("X-Praxis-Request-ID", "diagnosis-"+rand.Text())
	req.Header.Set("X-Praxis-Workspace-ID", b.Workspace)
	req.Header.Set("X-Praxis-Route-Revision", b.Revision)
	return req, nil
}
