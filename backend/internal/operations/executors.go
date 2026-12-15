package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

var (
	ErrTargetUnavailable  = errors.New("operations target service is unavailable or unconfigured")
	ErrRerunExecutorError = errors.New("schedule rerun executor failed or is unconfigured")
)

type TargetControlRequest struct {
	TenantID  string `json:"tenant_id"`
	CommandID string `json:"command_id"`
	Action    string `json:"action"`
	TargetID  string `json:"target_id"`
	ActorID   string `json:"actor_id"`
}

type TargetControlReceipt struct {
	RemoteReceiptID string `json:"receipt_id"`
	AffectedCount   int    `json:"affected_count"`
	Summary         string `json:"summary"`
}

// TargetControlExecutor invokes the owning target service to actually perform data repair, replay, or delete preflight (O02).
type TargetControlExecutor interface {
	Execute(ctx context.Context, req TargetControlRequest) (TargetControlReceipt, error)
}

// ScheduleRunExecutor invokes the owning service to actually re-execute a dead-lettered schedule run (O03).
type ScheduleRunExecutor interface {
	TriggerRerun(ctx context.Context, run ScheduleRun) (executionID string, outcome string, err error)
}

// HTTPTargetControlExecutor dispatches O02 data control commands to configured target service endpoints.
type HTTPTargetControlExecutor struct {
	Endpoints  map[string]string
	Token      string
	HTTPClient *http.Client
}

func NewHTTPTargetControlExecutorFromEnv() *HTTPTargetControlExecutor {
	endpoints := parseEndpointMap(os.Getenv("PRAXIS_OPS_TARGET_ENDPOINTS"))
	return &HTTPTargetControlExecutor{
		Endpoints:  endpoints,
		Token:      strings.TrimSpace(os.Getenv("PRAXIS_OPS_SERVICE_TOKEN")),
		HTTPClient: &http.Client{Timeout: 10 * time.Second},
	}
}

func (e *HTTPTargetControlExecutor) Execute(ctx context.Context, req TargetControlRequest) (TargetControlReceipt, error) {
	if e == nil || len(e.Endpoints) == 0 {
		return TargetControlReceipt{}, fmt.Errorf("%w: no target control endpoints configured", ErrTargetUnavailable)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(e.Endpoints[req.TargetID]), "/")
	if baseURL == "" {
		return TargetControlReceipt{}, fmt.Errorf("%w: no endpoint configured for target %q", ErrTargetUnavailable, req.TargetID)
	}
	body, err := json.Marshal(req)
	if err != nil {
		return TargetControlReceipt{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/internal/operations/data-control", bytes.NewReader(body))
	if err != nil {
		return TargetControlReceipt{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if e.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+e.Token)
	}
	client := e.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return TargetControlReceipt{}, fmt.Errorf("%w: %v", ErrTargetUnavailable, err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return TargetControlReceipt{}, fmt.Errorf("%w: target returned HTTP %d: %s", ErrTargetUnavailable, resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var receipt TargetControlReceipt
	if err := json.Unmarshal(respBytes, &receipt); err != nil {
		return TargetControlReceipt{}, fmt.Errorf("%w: invalid receipt JSON from target: %v", ErrTargetUnavailable, err)
	}
	if strings.TrimSpace(receipt.RemoteReceiptID) == "" {
		return TargetControlReceipt{}, fmt.Errorf("%w: target returned empty receipt_id", ErrTargetUnavailable)
	}
	return receipt, nil
}

// HTTPScheduleRunExecutor triggers a real schedule rerun on the owning service (O03).
type HTTPScheduleRunExecutor struct {
	ServiceEndpoints map[string]string
	Token            string
	HTTPClient       *http.Client
}

func NewHTTPScheduleRunExecutorFromEnv() *HTTPScheduleRunExecutor {
	return &HTTPScheduleRunExecutor{
		ServiceEndpoints: parseEndpointMap(os.Getenv("PRAXIS_OPS_SCHEDULE_ENDPOINTS")),
		Token:            strings.TrimSpace(os.Getenv("PRAXIS_OPS_SERVICE_TOKEN")),
		HTTPClient:       &http.Client{Timeout: 10 * time.Second},
	}
}

func (e *HTTPScheduleRunExecutor) TriggerRerun(ctx context.Context, run ScheduleRun) (string, string, error) {
	if e == nil || len(e.ServiceEndpoints) == 0 {
		return "", "", fmt.Errorf("%w: no schedule rerun endpoints configured", ErrRerunExecutorError)
	}
	baseURL := strings.TrimRight(strings.TrimSpace(e.ServiceEndpoints[run.OwnerService]), "/")
	if baseURL == "" {
		return "", "", fmt.Errorf("%w: no rerun endpoint for owner service %q", ErrRerunExecutorError, run.OwnerService)
	}
	payload, _ := json.Marshal(map[string]any{
		"tenant_id":     run.TenantID,
		"schedule_id":   run.ScheduleID,
		"run_id":        run.ID,
		"owner_service": run.OwnerService,
	})
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/internal/schedules/runs/"+run.ID+"/rerun", bytes.NewReader(payload))
	if err != nil {
		return "", "", err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Accept", "application/json")
	if e.Token != "" {
		httpReq.Header.Set("Authorization", "Bearer "+e.Token)
	}
	client := e.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return "", "", fmt.Errorf("%w: %v", ErrRerunExecutorError, err)
	}
	defer resp.Body.Close()
	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", "", fmt.Errorf("%w: owner service returned HTTP %d: %s", ErrRerunExecutorError, resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	var out struct {
		ExecutionID string `json:"execution_id"`
		Outcome     string `json:"outcome"`
	}
	if err := json.Unmarshal(respBytes, &out); err != nil || strings.TrimSpace(out.ExecutionID) == "" {
		return "", "", fmt.Errorf("%w: invalid rerun receipt from owner service", ErrRerunExecutorError)
	}
	if strings.TrimSpace(out.Outcome) == "" {
		out.Outcome = "executed"
	}
	return strings.TrimSpace(out.ExecutionID), strings.TrimSpace(out.Outcome), nil
}

func parseEndpointMap(raw string) map[string]string {
	out := make(map[string]string)
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return out
	}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}
