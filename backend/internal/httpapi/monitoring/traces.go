package monitoring

import (
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	validTraceIDHex    = regexp.MustCompile(`^[0-9a-f]{1,32}$`)
	validTenantIDRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,190}$`)
	validServiceNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	secretScrubRe      = regexp.MustCompile(`(?i)(Bearer\s+[A-Za-z0-9._~+/=-]+|postgres(?:ql)?://[^\s"']+|Cookie:\s*[^\s"';]+|sk-[A-Za-z0-9_-]{8,}|X-Amz-Signature=[A-Za-z0-9]+)`)
)

const (
	maxTraceSearchWindow = 24 * time.Hour
	maxLogSearchWindow   = 1 * time.Hour
	maxTraceQueryTimeout = 5 * time.Second
	maxTraceSearchLimit  = 50
	maxCorrelatedLogs    = 100
)

func isDevelopmentMode() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_DEVELOPMENT")), "true")
}

// useNativeMultitenancy controls whether X-Scope-OrgID is injected on outbound Tempo & Loki queries.
// Enabled by default in enterprise/K8s mode (non-dev), or explicitly via PRAXIS_MONITORING_NATIVE_MULTITENANCY=true.
func useNativeMultitenancy() bool {
	if raw := strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_NATIVE_MULTITENANCY")); raw != "" {
		return strings.EqualFold(raw, "true")
	}
	return !isDevelopmentMode()
}

func attachTenantScopeHeader(req *http.Request, tenantID string) {
	if req != nil && useNativeMultitenancy() && validTenantIDRe.MatchString(tenantID) {
		req.Header.Set("X-Scope-OrgID", tenantID)
	}
}

func scrubLogLine(line string) string {
	return secretScrubRe.ReplaceAllString(line, "[REDACTED]")
}

func normalizeTraceID(raw string) (string, bool) {
	s := strings.ToLower(strings.TrimSpace(raw))
	if !validTraceIDHex.MatchString(s) {
		return "", false
	}
	if len(s) < 32 {
		s = strings.Repeat("0", 32-len(s)) + s
	}
	if s == strings.Repeat("0", 32) {
		return "", false
	}
	return s, true
}

type traceSummary struct {
	TraceID       string `json:"trace_id"`
	RootService   string `json:"root_service"`
	RootOperation string `json:"root_operation"`
	StartMs       int64  `json:"start_ms"`
	DurationMs    int64  `json:"duration_ms"`
}

type traceSpanNode struct {
	SpanID        string            `json:"span_id"`
	ParentSpanID  string            `json:"parent_span_id,omitempty"`
	Service       string            `json:"service"`
	Operation     string            `json:"operation"`
	Kind          string            `json:"kind,omitempty"`
	StartOffsetMs float64           `json:"start_offset_ms"`
	DurationMs    float64           `json:"duration_ms"`
	Status        string            `json:"status"`
	Attributes    map[string]string `json:"attributes,omitempty"`
	Children      []*traceSpanNode  `json:"children,omitempty"`
}

type traceLogEntry struct {
	TimestampMs int64  `json:"timestamp_ms"`
	Service     string `json:"service"`
	Level       string `json:"level,omitempty"`
	Line        string `json:"line"`
}

type traceDetailResponse struct {
	TraceID         string           `json:"trace_id"`
	StartMs         int64            `json:"start_ms"`
	TotalDurationMs float64          `json:"total_duration_ms"`
	SpanCount       int              `json:"span_count"`
	ErrorCount      int              `json:"error_count"`
	Roots           []*traceSpanNode `json:"roots"`
	Logs            []traceLogEntry  `json:"logs"`
}

func tempoBaseURL() string {
	if raw := strings.TrimRight(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_TEMPO_URL")), "/"); raw != "" {
		return raw
	}
	return "http://tempo:3200"
}

func lokiBaseURL() string {
	if raw := strings.TrimRight(strings.TrimSpace(os.Getenv("PRAXIS_MONITORING_LOKI_URL")), "/"); raw != "" {
		return raw
	}
	return "http://loki:3100"
}

var telemetryHTTPClient = &http.Client{Timeout: 8 * time.Second}

func handleTracesSearch(ctx context.Context, tenantID string, rawQuery string) (map[string]any, int, string) {
	tenantID = strings.TrimSpace(tenantID)
	if !validTenantIDRe.MatchString(tenantID) {
		return nil, http.StatusForbidden, "tenant_required"
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, http.StatusBadRequest, "invalid_request"
	}
	// Reject forged tenant_id or raw tags injection
	if forged := strings.TrimSpace(q.Get("tenant_id")); forged != "" && forged != tenantID {
		return nil, http.StatusForbidden, "tenant_mismatch"
	}
	if strings.TrimSpace(q.Get("tags")) != "" {
		return nil, http.StatusBadRequest, "forged_tags_forbidden"
	}
	traceID := strings.ToLower(strings.TrimSpace(q.Get("trace_id")))
	service := strings.TrimSpace(q.Get("service"))
	if service != "" && service != "all" && !validServiceNameRe.MatchString(service) {
		return nil, http.StatusBadRequest, "invalid_service"
	}
	limit := 20
	if rawLimit := strings.TrimSpace(q.Get("limit")); rawLimit != "" {
		if parsed, pErr := strconv.Atoi(rawLimit); pErr == nil && parsed > 0 {
			if parsed > maxTraceSearchLimit {
				parsed = maxTraceSearchLimit
			}
			limit = parsed
		}
	}
	if traceID != "" {
		normID, ok := normalizeTraceID(traceID)
		if !ok {
			return nil, http.StatusBadRequest, "invalid_trace_id"
		}
		traceID = normID
		detail, status, code := handleTracesDetail(ctx, tenantID, "trace_id="+traceID)
		if status != http.StatusOK {
			if status == http.StatusNotFound {
				return map[string]any{"traces": []traceSummary{}}, http.StatusOK, ""
			}
			return nil, status, code
		}
		rootSvc, rootOp := "", ""
		if len(detail.Roots) > 0 {
			rootSvc = detail.Roots[0].Service
			rootOp = detail.Roots[0].Operation
		}
		return map[string]any{"traces": []traceSummary{{
			TraceID:       traceID,
			RootService:   rootSvc,
			RootOperation: rootOp,
			StartMs:       detail.StartMs,
			DurationMs:    int64(detail.TotalDurationMs),
		}}}, http.StatusOK, ""
	}

	params := url.Values{}
	params.Set("limit", strconv.Itoa(limit))
	tags := make([]string, 0, 2)
	if !isDevelopmentMode() {
		tags = append(tags, "praxis.tenant_id="+tenantID)
	}
	if service != "" && service != "all" {
		tags = append(tags, "service.name="+service)
	}
	if len(tags) > 0 {
		params.Set("tags", strings.Join(tags, " "))
	}
	var fromMs, toMs int64
	if rawFrom := strings.TrimSpace(q.Get("from_ms")); rawFrom != "" {
		if ms, pErr := strconv.ParseInt(rawFrom, 10, 64); pErr == nil && ms > 0 {
			fromMs = ms
			params.Set("start", strconv.FormatInt(ms/1000, 10))
		}
	}
	if rawTo := strings.TrimSpace(q.Get("to_ms")); rawTo != "" {
		if ms, pErr := strconv.ParseInt(rawTo, 10, 64); pErr == nil && ms > 0 {
			toMs = ms
			params.Set("end", strconv.FormatInt(ms/1000, 10))
		}
	}
	if fromMs > 0 && toMs > 0 {
		if toMs < fromMs || time.Duration(toMs-fromMs)*time.Millisecond > maxTraceSearchWindow {
			return nil, http.StatusBadRequest, "time_window_exceeded"
		}
	}

	queryCtx, cancel := context.WithTimeout(ctx, maxTraceQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(queryCtx, http.MethodGet, tempoBaseURL()+"/api/search?"+params.Encode(), nil)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "tempo_unavailable"
	}
	attachTenantScopeHeader(req, tenantID)
	resp, err := telemetryHTTPClient.Do(req)
	if err != nil {
		return nil, http.StatusServiceUnavailable, "tempo_unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, http.StatusBadGateway, "tempo_query_failed"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return nil, http.StatusBadGateway, "tempo_query_failed"
	}
	var tempoResp struct {
		Traces []struct {
			TraceID           string `json:"traceID"`
			RootServiceName   string `json:"rootServiceName"`
			RootTraceName     string `json:"rootTraceName"`
			StartTimeUnixNano string `json:"startTimeUnixNano"`
			DurationMs        int64  `json:"durationMs"`
		} `json:"traces"`
	}
	if err := json.Unmarshal(body, &tempoResp); err != nil {
		return nil, http.StatusBadGateway, "tempo_response_invalid"
	}
	out := make([]traceSummary, 0, len(tempoResp.Traces))
	for _, tr := range tempoResp.Traces {
		startNs, _ := strconv.ParseInt(tr.StartTimeUnixNano, 10, 64)
		tid := tr.TraceID
		if norm, ok := normalizeTraceID(tid); ok {
			tid = norm
		}
		out = append(out, traceSummary{
			TraceID:       tid,
			RootService:   tr.RootServiceName,
			RootOperation: tr.RootTraceName,
			StartMs:       startNs / 1e6,
			DurationMs:    tr.DurationMs,
		})
	}
	return map[string]any{"traces": out}, http.StatusOK, ""
}

func decodeIDHex(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if _, err := hex.DecodeString(raw); err == nil && len(raw)%2 == 0 {
		return strings.ToLower(raw)
	}
	if decoded, err := base64.StdEncoding.DecodeString(raw); err == nil {
		return hex.EncodeToString(decoded)
	}
	if decoded, err := base64.RawStdEncoding.DecodeString(raw); err == nil {
		return hex.EncodeToString(decoded)
	}
	return raw
}

type otlpAnyValue struct {
	StringValue *string  `json:"stringValue"`
	IntValue    any      `json:"intValue"`
	DoubleValue *float64 `json:"doubleValue"`
	BoolValue   *bool    `json:"boolValue"`
}

func (v otlpAnyValue) String() string {
	if v.StringValue != nil {
		return *v.StringValue
	}
	if v.IntValue != nil {
		return fmt.Sprint(v.IntValue)
	}
	if v.DoubleValue != nil {
		return strconv.FormatFloat(*v.DoubleValue, 'f', -1, 64)
	}
	if v.BoolValue != nil {
		return strconv.FormatBool(*v.BoolValue)
	}
	return ""
}

var safeSpanAttrAllowlist = map[string]bool{
	"http.method": true, "http.request.method": true, "http.route": true,
	"http.status_code": true, "http.response.status_code": true,
	"url.path": true, "db.system": true, "db.operation": true,
	"rpc.system": true, "rpc.service": true, "rpc.method": true,
	"error.type": true, "otel.status_description": true,
	"praxis.route_key": true, "praxis.provider": true,
}

func handleTracesDetail(ctx context.Context, tenantID string, rawQuery string) (traceDetailResponse, int, string) {
	tenantID = strings.TrimSpace(tenantID)
	if !validTenantIDRe.MatchString(tenantID) {
		return traceDetailResponse{}, http.StatusForbidden, "tenant_required"
	}
	q, err := url.ParseQuery(rawQuery)
	if err != nil {
		return traceDetailResponse{}, http.StatusBadRequest, "invalid_request"
	}
	if forged := strings.TrimSpace(q.Get("tenant_id")); forged != "" && forged != tenantID {
		return traceDetailResponse{}, http.StatusForbidden, "tenant_mismatch"
	}
	traceID, ok := normalizeTraceID(q.Get("trace_id"))
	if !ok {
		return traceDetailResponse{}, http.StatusBadRequest, "invalid_trace_id"
	}

	queryCtx, cancel := context.WithTimeout(ctx, maxTraceQueryTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(queryCtx, http.MethodGet, tempoBaseURL()+"/api/traces/"+traceID, nil)
	if err != nil {
		return traceDetailResponse{}, http.StatusServiceUnavailable, "tempo_unavailable"
	}
	attachTenantScopeHeader(req, tenantID)
	resp, err := telemetryHTTPClient.Do(req)
	if err != nil {
		return traceDetailResponse{}, http.StatusServiceUnavailable, "tempo_unavailable"
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return traceDetailResponse{}, http.StatusNotFound, "trace_not_found"
	}
	if resp.StatusCode != http.StatusOK {
		return traceDetailResponse{}, http.StatusBadGateway, "tempo_query_failed"
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return traceDetailResponse{}, http.StatusBadGateway, "tempo_query_failed"
	}

	var rawTrace struct {
		Batches []struct {
			Resource struct {
				Attributes []struct {
					Key   string       `json:"key"`
					Value otlpAnyValue `json:"value"`
				} `json:"attributes"`
			} `json:"resource"`
			ScopeSpans []struct {
				Spans []struct {
					SpanID            string `json:"spanId"`
					ParentSpanID      string `json:"parentSpanId"`
					Name              string `json:"name"`
					Kind              any    `json:"kind"`
					StartTimeUnixNano string `json:"startTimeUnixNano"`
					EndTimeUnixNano   string `json:"endTimeUnixNano"`
					Status            struct {
						Code    any    `json:"code"`
						Message string `json:"message"`
					} `json:"status"`
					Attributes []struct {
						Key   string       `json:"key"`
						Value otlpAnyValue `json:"value"`
					} `json:"attributes"`
				} `json:"spans"`
			} `json:"scopeSpans"`
		} `json:"batches"`
	}
	if err := json.Unmarshal(body, &rawTrace); err != nil {
		return traceDetailResponse{}, http.StatusBadGateway, "tempo_response_invalid"
	}

	type rawSpan struct {
		node    *traceSpanNode
		startNs int64
		endNs   int64
	}
	var spans []rawSpan
	var minStartNs, maxEndNs int64
	errorCount := 0
	matchedTenant := false

	for _, batch := range rawTrace.Batches {
		svc := "unknown"
		for _, attr := range batch.Resource.Attributes {
			if attr.Key == "service.name" && attr.Value.String() != "" {
				svc = attr.Value.String()
			}
			if attr.Key == "praxis.tenant_id" || attr.Key == "tenant_id" {
				if val := strings.TrimSpace(attr.Value.String()); val != "" {
					if val != tenantID {
						return traceDetailResponse{}, http.StatusNotFound, "trace_not_found"
					}
					matchedTenant = true
				}
			}
		}
		for _, ss := range batch.ScopeSpans {
			for _, sp := range ss.Spans {
				for _, a := range sp.Attributes {
					if a.Key == "praxis.tenant_id" || a.Key == "tenant_id" {
						if val := strings.TrimSpace(a.Value.String()); val != "" {
							if val != tenantID {
								return traceDetailResponse{}, http.StatusNotFound, "trace_not_found"
							}
							matchedTenant = true
						}
					}
				}
				startNs, _ := strconv.ParseInt(sp.StartTimeUnixNano, 10, 64)
				endNs, _ := strconv.ParseInt(sp.EndTimeUnixNano, 10, 64)
				if startNs > 0 && (minStartNs == 0 || startNs < minStartNs) {
					minStartNs = startNs
				}
				if endNs > maxEndNs {
					maxEndNs = endNs
				}
				status := "ok"
				codeStr := strings.ToUpper(fmt.Sprint(sp.Status.Code))
				if codeStr == "2" || strings.Contains(codeStr, "ERROR") {
					status = "error"
					errorCount++
				}
				attrs := map[string]string{}
				for _, a := range sp.Attributes {
					if safeSpanAttrAllowlist[a.Key] {
						if val := a.Value.String(); val != "" {
							attrs[a.Key] = val
						}
					}
					if (a.Key == "http.status_code" || a.Key == "http.response.status_code") && status == "ok" {
						if code, _ := strconv.Atoi(a.Value.String()); code >= 500 {
							status = "error"
							errorCount++
						}
					}
				}
				if sp.Status.Message != "" {
					attrs["status.message"] = sp.Status.Message
				}
				if len(attrs) == 0 {
					attrs = nil
				}
				node := &traceSpanNode{
					SpanID:       decodeIDHex(sp.SpanID),
					ParentSpanID: decodeIDHex(sp.ParentSpanID),
					Service:      svc,
					Operation:    sp.Name,
					Kind:         fmt.Sprint(sp.Kind),
					Status:       status,
					Attributes:   attrs,
				}
				spans = append(spans, rawSpan{node: node, startNs: startNs, endNs: endNs})
			}
		}
	}

	if !matchedTenant && !isDevelopmentMode() {
		return traceDetailResponse{}, http.StatusNotFound, "trace_not_found"
	}

	sort.Slice(spans, func(i, j int) bool { return spans[i].startNs < spans[j].startNs })
	byID := make(map[string]*traceSpanNode, len(spans))
	for _, s := range spans {
		s.node.StartOffsetMs = float64(s.startNs-minStartNs) / 1e6
		dur := float64(s.endNs-s.startNs) / 1e6
		if dur < 0 {
			dur = 0
		}
		s.node.DurationMs = dur
		byID[s.node.SpanID] = s.node
	}
	roots := make([]*traceSpanNode, 0, 2)
	for _, s := range spans {
		parent := byID[s.node.ParentSpanID]
		if parent != nil && parent != s.node {
			parent.Children = append(parent.Children, s.node)
		} else {
			roots = append(roots, s.node)
		}
	}

	totalDur := float64(maxEndNs-minStartNs) / 1e6
	if totalDur < 0 {
		totalDur = 0
	}

	// Best-effort correlated Loki logs query by trace_id scoped to tenantID
	logs := fetchCorrelatedLogs(queryCtx, tenantID, traceID, minStartNs, maxEndNs)

	return traceDetailResponse{
		TraceID:         traceID,
		StartMs:         minStartNs / 1e6,
		TotalDurationMs: totalDur,
		SpanCount:       len(spans),
		ErrorCount:      errorCount,
		Roots:           roots,
		Logs:            logs,
	}, http.StatusOK, ""
}

func fetchCorrelatedLogs(ctx context.Context, tenantID string, traceID string, minStartNs, maxEndNs int64) []traceLogEntry {
	now := time.Now()
	start := now.Add(-1 * time.Hour)
	end := now.Add(1 * time.Minute)
	if minStartNs > 0 {
		start = time.Unix(0, minStartNs).Add(-5 * time.Second)
	}
	if maxEndNs > 0 {
		end = time.Unix(0, maxEndNs).Add(10 * time.Second)
	}
	if end.Sub(start) > maxLogSearchWindow {
		start = end.Add(-maxLogSearchWindow)
	}
	params := url.Values{}
	query := fmt.Sprintf(`{service_name=~".+", service_name!="praxis-tempo"} |= %q`, traceID)
	params.Set("query", query)
	params.Set("start", strconv.FormatInt(start.UnixNano(), 10))
	params.Set("end", strconv.FormatInt(end.UnixNano(), 10))
	params.Set("limit", strconv.Itoa(maxCorrelatedLogs))
	params.Set("direction", "forward")

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, lokiBaseURL()+"/loki/api/v1/query_range?"+params.Encode(), nil)
	if err != nil {
		return []traceLogEntry{}
	}
	attachTenantScopeHeader(req, tenantID)
	resp, err := telemetryHTTPClient.Do(req)
	if err != nil {
		return []traceLogEntry{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return []traceLogEntry{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return []traceLogEntry{}
	}
	var lokiResp struct {
		Data struct {
			Result []struct {
				Stream map[string]string `json:"stream"`
				Values [][]string        `json:"values"`
			} `json:"result"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &lokiResp); err != nil {
		return []traceLogEntry{}
	}
	devMode := isDevelopmentMode()
	entries := make([]traceLogEntry, 0, 16)
	for _, stream := range lokiResp.Data.Result {
		streamTenant := strings.TrimSpace(stream.Stream["tenant_id"])
		if streamTenant != "" && streamTenant != tenantID {
			continue
		}
		svc := stream.Stream["service_name"]
		for _, pair := range stream.Values {
			if len(pair) < 2 {
				continue
			}
			line := pair[1]
			if !logLineAuthorizedForTenant(line, streamTenant, tenantID, traceID, devMode) {
				continue
			}
			tsNs, _ := strconv.ParseInt(pair[0], 10, 64)
			entries = append(entries, traceLogEntry{
				TimestampMs: tsNs / 1e6,
				Service:     svc,
				Level:       stream.Stream["level"],
				Line:        scrubLogLine(line),
			})
			if len(entries) >= maxCorrelatedLogs {
				break
			}
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].TimestampMs < entries[j].TimestampMs })
	return entries
}

// logLineAuthorizedForTenant enforces strict exact-field matching for trace_id and tenant_id
// (fail-closed in production when tenant_id is missing or only prefix-matches).
func logLineAuthorizedForTenant(line, streamTenant, tenantID, traceID string, devMode bool) bool {
	var parsed map[string]any
	if err := json.Unmarshal([]byte(line), &parsed); err != nil {
		if !devMode {
			return false
		}
		return strings.Contains(line, traceID)
	}
	lineTraceID, _ := parsed["trace_id"].(string)
	if strings.TrimSpace(lineTraceID) != "" && !strings.EqualFold(strings.TrimSpace(lineTraceID), traceID) {
		return false
	}
	if !devMode && !strings.EqualFold(strings.TrimSpace(lineTraceID), traceID) {
		return false
	}
	lineTenant, _ := parsed["tenant_id"].(string)
	effectiveTenant := strings.TrimSpace(lineTenant)
	if effectiveTenant == "" {
		effectiveTenant = strings.TrimSpace(streamTenant)
	}
	if effectiveTenant != "" && effectiveTenant != tenantID {
		return false
	}
	if !devMode && effectiveTenant != tenantID {
		return false
	}
	return true
}
