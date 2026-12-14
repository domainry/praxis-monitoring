package prometheuspipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/domainry/praxis-identity-sdk/serviceidentity"
	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

const (
	maximumExemplarSeries    = 64
	maximumExemplarsPerGroup = 64
)

func (client *Client) QueryExemplar(ctx context.Context, tenantID string, request domain.ExemplarLookupRequest) (domain.TraceExemplar, error) {
	if client == nil || ctx == nil || !tenantIDPattern.MatchString(tenantID) || request.Validate() != nil {
		return domain.TraceExemplar{}, domain.ErrInvalidExemplar
	}
	configured, exists := client.profiles[tenantID]
	if !exists {
		return domain.TraceExemplar{}, domain.ErrPipelineNotConfigured
	}
	startsAt, endsAt := request.StartsAt.UTC(), request.EndsAt.UTC()
	form := url.Values{}
	form.Set("query", exemplarQuery(request.Service))
	form.Set("start", strconv.FormatInt(startsAt.Unix(), 10))
	form.Set("end", strconv.FormatInt(endsAt.Unix(), 10))

	target := *configured.endpoint
	target.Path = strings.TrimRight(target.Path, "/") + "/api/v1/query_exemplars"
	httpRequest, err := http.NewRequestWithContext(ctx, http.MethodPost, target.String(), strings.NewReader(form.Encode()))
	if err != nil {
		return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
	}
	httpRequest.Header.Set("Accept", "application/json")
	httpRequest.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if configured.audience != "" {
		token, tokenErr := client.issuer.Token(ctx, tenantID, configured.audience, []serviceidentity.Grant{{Resource: "monitoring.pipeline", Action: "read"}})
		if tokenErr != nil {
			return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
		}
		httpRequest.Header.Set("Authorization", "Bearer "+token.Bearer())
	}

	response, err := configured.httpClient.Do(httpRequest)
	if err != nil {
		return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || !jsonContentType(response.Header.Get("Content-Type")) || response.ContentLength > maximumResponseBytes {
		return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
	}
	payload, err := io.ReadAll(io.LimitReader(response.Body, maximumResponseBytes+1))
	if err != nil || len(payload) > maximumResponseBytes {
		return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
	}
	defer clear(payload)
	return parseExemplarResponse(payload, startsAt, endsAt)
}

func exemplarQuery(service string) string {
	return `{job=` + strconv.Quote(service) + `,__name__=~".+_bucket"}`
}

type exemplarResponseEnvelope struct {
	Status   string                 `json:"status"`
	Data     []exemplarSeriesResult `json:"data"`
	Warnings []string               `json:"warnings,omitempty"`
	Infos    []string               `json:"infos,omitempty"`
}

type exemplarSeriesResult struct {
	SeriesLabels map[string]string `json:"seriesLabels"`
	Exemplars    []exemplarItem    `json:"exemplars"`
}

type exemplarItem struct {
	Labels    map[string]string `json:"labels"`
	Value     string            `json:"value"`
	Timestamp float64           `json:"timestamp"`
}

func parseExemplarResponse(payload []byte, startsAt, endsAt time.Time) (domain.TraceExemplar, error) {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	var envelope exemplarResponseEnvelope
	if err := decoder.Decode(&envelope); err != nil || !errors.Is(decoder.Decode(&struct{}{}), io.EOF) ||
		envelope.Status != "success" || len(envelope.Warnings) > 0 || len(envelope.Infos) > 0 || len(envelope.Data) > maximumExemplarSeries {
		return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
	}

	var best domain.TraceExemplar
	found := false
	for _, group := range envelope.Data {
		if len(group.Exemplars) > maximumExemplarsPerGroup {
			return domain.TraceExemplar{}, domain.ErrPipelineUnavailable
		}
		for _, item := range group.Exemplars {
			if math.IsNaN(item.Timestamp) || math.IsInf(item.Timestamp, 0) || item.Timestamp <= 0 {
				continue
			}
			parsedValue, err := strconv.ParseFloat(item.Value, 64)
			if err != nil || math.IsNaN(parsedValue) || math.IsInf(parsedValue, 0) || parsedValue < 0 {
				continue
			}
			observedAt := time.UnixMilli(int64(math.Round(item.Timestamp * 1000))).UTC()
			if observedAt.Before(startsAt) || observedAt.After(endsAt) {
				continue
			}
			candidate := domain.TraceExemplar{
				TraceID:    item.Labels["trace_id"],
				SpanID:     item.Labels["span_id"],
				Value:      parsedValue,
				ObservedAt: observedAt,
			}
			if candidate.Validate() != nil {
				continue
			}
			if !found || exemplarBetter(candidate, best) {
				best = candidate
				found = true
			}
		}
	}
	if !found {
		return domain.TraceExemplar{}, domain.ErrExemplarNotFound
	}
	return best, nil
}

func exemplarBetter(candidate, current domain.TraceExemplar) bool {
	if !candidate.ObservedAt.Equal(current.ObservedAt) {
		return candidate.ObservedAt.After(current.ObservedAt)
	}
	if candidate.Value != current.Value {
		return candidate.Value > current.Value
	}
	return candidate.TraceID < current.TraceID
}
