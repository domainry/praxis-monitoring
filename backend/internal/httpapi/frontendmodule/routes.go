package frontendmodule

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/domainry/domainry-foundation/httpresponse"
)

const (
	ModuleBasePath = "/praxis/modules/praxis-monitoring/0.1.13"
	manifestPath   = ModuleBasePath + "/module.json"
	assetName      = "praxis-monitoring-module.v0.1.13.js"
	assetPath      = ModuleBasePath + "/" + assetName
)

//go:embed assets/module.json assets/praxis-monitoring-module.v0.1.13.js
var distribution embed.FS

type descriptor struct {
	Schema, ModuleKey, OwnerService, Version, ShellContractVersion, FrontendEntry string
	ContentDigestSHA256, Integrity, MinimumConsoleVersion                         string
	Routes                                                                        []descriptorRoute `json:"routes"`
	Navigation                                                                    []navigationItem  `json:"navigation"`
	APIBindings                                                                   []apiBinding      `json:"api_bindings"`
	Locales                                                                       []string          `json:"locales"`
}

func (value *descriptor) UnmarshalJSON(data []byte) error {
	type wire struct {
		Schema                string            `json:"schema"`
		ModuleKey             string            `json:"module_key"`
		OwnerService          string            `json:"owner_service"`
		Version               string            `json:"version"`
		ShellContractVersion  string            `json:"shell_contract_version"`
		FrontendEntry         string            `json:"frontend_entry"`
		ContentDigestSHA256   string            `json:"content_digest_sha256"`
		Integrity             string            `json:"integrity"`
		Routes                []descriptorRoute `json:"routes"`
		Navigation            []navigationItem  `json:"navigation"`
		APIBindings           []apiBinding      `json:"api_bindings"`
		Locales               []string          `json:"locales"`
		MinimumConsoleVersion string            `json:"minimum_console_version"`
	}
	var decoded wire
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&decoded) != nil {
		return errors.New("monitoring frontend descriptor is invalid")
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("monitoring frontend descriptor is invalid")
	}
	*value = descriptor{decoded.Schema, decoded.ModuleKey, decoded.OwnerService, decoded.Version, decoded.ShellContractVersion, decoded.FrontendEntry, decoded.ContentDigestSHA256, decoded.Integrity, decoded.MinimumConsoleVersion, decoded.Routes, decoded.Navigation, decoded.APIBindings, decoded.Locales}
	return nil
}

type descriptorRoute struct {
	Path                 string   `json:"path"`
	Export               string   `json:"export"`
	RequiredCapabilities []string `json:"required_capabilities"`
}
type navigationItem struct {
	Group                string            `json:"group"`
	Key                  string            `json:"key"`
	Route                string            `json:"route"`
	Icon                 string            `json:"icon"`
	Labels               map[string]string `json:"labels"`
	RequiredCapabilities []string          `json:"required_capabilities"`
}
type apiBinding struct {
	Audience           string   `json:"audience"`
	PathPrefixes       []string `json:"path_prefixes"`
	Methods            []string `json:"methods"`
	BrowserSessionPath string   `json:"browser_session_path"`
}
type routes struct {
	manifest, asset []byte
	etag            string
}

func NewRoutes() (http.Handler, error) {
	manifest, err := distribution.ReadFile("assets/module.json")
	if err != nil {
		return nil, errors.New("read embedded monitoring descriptor")
	}
	asset, err := distribution.ReadFile("assets/" + assetName)
	if err != nil {
		return nil, errors.New("read embedded monitoring module")
	}
	if len(manifest) == 0 || len(manifest) > 64<<10 || len(asset) == 0 || len(asset) > 4<<20 {
		return nil, errors.New("monitoring frontend distribution size is invalid")
	}
	var value descriptor
	if json.Unmarshal(manifest, &value) != nil || validateDescriptor(value, asset) != nil {
		return nil, errors.New("monitoring frontend descriptor contract is invalid")
	}
	return &routes{manifest: bytes.Clone(manifest), asset: bytes.Clone(asset), etag: `"sha256-` + value.ContentDigestSHA256 + `"`}, nil
}

func validateDescriptor(value descriptor, asset []byte) error {
	capability := []string{"monitoring.overview.read"}
	expertLinkCapability := []string{"monitoring.overview.read", "monitoring.expert_link.read"}
	expectedRoutes := []struct {
		path, exported string
		capabilities   []string
	}{
		{"/monitoring/overview", "mountPraxisMonitoringOverview", capability}, {"/monitoring/services", "mountPraxisMonitoringServices", capability},
		{"/monitoring/capacity", "mountPraxisMonitoringCapacity", capability}, {"/monitoring/queues", "mountPraxisMonitoringQueues", capability},
		{"/monitoring/dependencies", "mountPraxisMonitoringDependencies", capability}, {"/monitoring/slo", "mountPraxisMonitoringSLO", capability},
		{"/monitoring/alerts", "mountPraxisMonitoringAlerts", capability},
		{"/monitoring/diagnosis", "mountPraxisMonitoringDiagnosis", capability}, {"/monitoring/traces", "mountPraxisMonitoringTraces", expertLinkCapability},
		{"/monitoring/controls", "mountPraxisMonitoringControls", []string{"monitoring.overview.read", "monitoring.maintenance.manage"}},
		{"/monitoring/pipeline", "mountPraxisMonitoringPipeline", capability},
	}
	if value.Schema != "praxis-console-source-module-v1" || value.ModuleKey != "praxis-monitoring" || value.OwnerService != "praxis-monitoring" ||
		value.Version != "0.1.13" || value.ShellContractVersion != "praxis-console-shell-v1" || value.FrontendEntry != assetPath || value.MinimumConsoleVersion != "0.1.0" ||
		len(value.Routes) != len(expectedRoutes) || len(value.Navigation) != 11 || len(value.APIBindings) != 1 || !exactStrings(value.Locales, []string{"en-US", "zh-CN", "ja-JP"}) {
		return errors.New("descriptor identity is invalid")
	}
	for index, expected := range expectedRoutes {
		if value.Routes[index].Path != expected.path || value.Routes[index].Export != expected.exported || !exactStrings(value.Routes[index].RequiredCapabilities, expected.capabilities) {
			return errors.New("descriptor route is invalid")
		}
	}
	binding := value.APIBindings[0]
	if binding.Audience != "praxis-monitoring" || !exactStrings(binding.PathPrefixes, []string{"/api/monitoring-management/v1/"}) || !exactStrings(binding.Methods, []string{"GET", "POST"}) || binding.BrowserSessionPath != "/api/monitoring/v1/auth" {
		return errors.New("descriptor API binding is invalid")
	}
	expectedNavigation := []struct {
		key, route, icon, english, chinese, japanese string
		capabilities                                 []string
	}{
		{"monitoring-overview", "/monitoring/overview", "activity", "Monitoring", "监控概览", "監視概要", capability},
		{"monitoring-services", "/monitoring/services", "server", "Services", "服务", "サービス", capability},
		{"monitoring-capacity", "/monitoring/capacity", "activity", "Capacity", "容量", "容量", capability},
		{"monitoring-queues", "/monitoring/queues", "activity", "Queues", "队列", "キュー", capability},
		{"monitoring-dependencies", "/monitoring/dependencies", "server", "Dependencies", "依赖", "依存関係", capability},
		{"monitoring-slo", "/monitoring/slo", "activity", "SLO and error budget", "SLO 与错误预算", "SLO とエラーバジェット", capability},
		{"monitoring-alerts", "/monitoring/alerts", "shield-check", "Alerts and incidents", "告警与事件", "アラートとインシデント", capability},
		{"monitoring-diagnosis", "/monitoring/diagnosis", "shield-check", "Diagnosis", "诊断", "診断", capability},
		{"monitoring-traces", "/monitoring/traces", "network", "Trace and logs", "Trace 与日志", "Trace とログ", expertLinkCapability},
		{"monitoring-controls", "/monitoring/controls", "shield-check", "Controls", "处置", "コントロール", []string{"monitoring.overview.read", "monitoring.maintenance.manage"}},
		{"monitoring-pipeline", "/monitoring/pipeline", "network", "Monitoring pipeline", "监控流水线", "監視パイプライン", capability},
	}
	for index, item := range value.Navigation {
		expected := expectedNavigation[index]
		if item.Group != "overview" || item.Key != expected.key || item.Route != expected.route || item.Icon != expected.icon || len(item.Labels) != 3 ||
			item.Labels["en-US"] != expected.english || item.Labels["zh-CN"] != expected.chinese || item.Labels["ja-JP"] != expected.japanese || !exactStrings(item.RequiredCapabilities, expected.capabilities) {
			return errors.New("descriptor navigation is invalid")
		}
	}
	digest := sha256.Sum256(asset)
	declared, err := hex.DecodeString(value.ContentDigestSHA256)
	if err != nil || len(declared) != sha256.Size || subtle.ConstantTimeCompare(declared, digest[:]) != 1 {
		return errors.New("descriptor digest mismatch")
	}
	integrity, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(value.Integrity, "sha256-"))
	if !strings.HasPrefix(value.Integrity, "sha256-") || err != nil || subtle.ConstantTimeCompare(integrity, digest[:]) != 1 {
		return errors.New("descriptor integrity mismatch")
	}
	return nil
}

func exactStrings(actual, expected []string) bool {
	if len(actual) != len(expected) {
		return false
	}
	for index := range expected {
		if actual[index] != expected[index] {
			return false
		}
	}
	return true
}

func (handler *routes) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	setSecurityHeaders(response.Header())
	if request == nil || request.URL == nil || request.URL.RawQuery != "" || request.URL.Fragment != "" {
		httpresponse.WriteError(response, request, httpresponse.Failure{Status: http.StatusBadRequest, Code: "monitoring.frontend_request_invalid"})
		return
	}
	if request.Method != http.MethodGet && request.Method != http.MethodHead {
		response.Header().Set("Allow", "GET, HEAD")
		httpresponse.WriteError(response, request, httpresponse.Failure{Status: http.StatusMethodNotAllowed, Code: "monitoring.frontend_method_not_allowed"})
		return
	}
	switch request.URL.Path {
	case manifestPath:
		response.Header().Set("Cache-Control", "no-store")
		response.Header().Set("Content-Type", "application/json")
		handler.write(response, request, handler.manifest)
	case assetPath:
		response.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		response.Header().Set("Content-Type", "text/javascript; charset=utf-8")
		response.Header().Set("ETag", handler.etag)
		if request.Header.Get("If-None-Match") == handler.etag {
			response.WriteHeader(http.StatusNotModified)
			return
		}
		handler.write(response, request, handler.asset)
	default:
		httpresponse.WriteError(response, request, httpresponse.Failure{Status: http.StatusNotFound, Code: "monitoring.frontend_not_found"})
	}
}

func (handler *routes) write(response http.ResponseWriter, request *http.Request, content []byte) {
	response.Header().Set("Content-Length", strconv.Itoa(len(content)))
	response.WriteHeader(http.StatusOK)
	if request.Method != http.MethodHead {
		_, _ = response.Write(content)
	}
}
func setSecurityHeaders(header http.Header) {
	header.Set("Content-Security-Policy", "default-src 'none'; base-uri 'none'; frame-ancestors 'none'")
	header.Set("Cross-Origin-Resource-Policy", "same-origin")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("X-Robots-Tag", "noindex, nofollow")
}
