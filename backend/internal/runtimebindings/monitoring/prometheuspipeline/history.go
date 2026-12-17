package prometheuspipeline

import (
	"context"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

// Only fixed queries reach the authenticated, tenant-specific gateway.
func (client *Client) History(ctx context.Context, tenantID, window string, now time.Time) (domain.History, error) {
	if client == nil || !tenantIDPattern.MatchString(tenantID) || now.IsZero() {
		return domain.History{}, domain.ErrPipelineUnavailable
	}
	profile, ok := client.profiles[tenantID]
	if !ok {
		return domain.History{}, domain.ErrNotConfigured
	}
	var step, count int64
	switch window {
	case "24h":
		step, count = 300, 288
	case "7d":
		step, count = 1800, 336
	default:
		return domain.History{}, domain.ErrPipelineUnavailable
	}
	end := now.Unix()
	h := domain.History{Window: window, Start: end - (count-1)*step, End: end, Step: step, Points: []domain.HistoryPoint{}}
	seconds := strconv.FormatInt(step, 10)
	expr := `count_values("status",max by(owner)(last_over_time(domainry_owner_status{owner!=""}[` + seconds + `s])))`
	form := url.Values{"query": {expr}, "start": {strconv.FormatInt(h.Start, 10)}, "end": {strconv.FormatInt(end, 10)}, "step": {seconds}, "timeout": {"5s"}, "limit": {"5"}}
	payload, err := client.query(ctx, tenantID, profile, "/api/v1/query_range", form)
	if err != nil {
		return domain.History{}, err
	}
	defer clear(payload)
	return parseHistory(payload, h)
}

func parseHistory(payload []byte, h domain.History) (domain.History, error) {
	var response struct {
		Status string
		Data   struct {
			ResultType string
			Result     []struct {
				Metric map[string]string
				Values [][]json.RawMessage
			}
		}
	}
	invalid := func() (domain.History, error) { return domain.History{}, domain.ErrPipelineUnavailable }
	if json.Unmarshal(payload, &response) != nil || response.Status != "success" || response.Data.ResultType != "matrix" || response.Data.Result == nil || len(response.Data.Result) > 4 {
		return invalid()
	}
	byTime := map[int64]domain.HistoryPoint{}
	seen := map[string]bool{}
	for _, series := range response.Data.Result {
		state := series.Metric["status"]
		if len(series.Metric) != 1 || seen[state] || len(series.Values) == 0 || len(series.Values) > 336 {
			return invalid()
		}
		seen[state] = true
		var last int64
		for _, pair := range series.Values {
			var ts int64
			var raw string
			if len(pair) != 2 || json.Unmarshal(pair[0], &ts) != nil || json.Unmarshal(pair[1], &raw) != nil || ts < h.Start || ts > h.End || ts <= last || (ts-h.Start)%h.Step != 0 {
				return invalid()
			}
			last = ts
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 1000000 {
				return invalid()
			}
			p := byTime[ts]
			p.Time = ts
			switch state {
			case "0":
				p.Healthy = n
			case "1":
				p.Degraded = n
			case "2":
				p.Unavailable = n
			case "3":
				p.Unknown = n
			default:
				return invalid()
			}
			byTime[ts] = p
		}
	}
	for _, p := range byTime {
		h.Points = append(h.Points, p)
	}
	sort.Slice(h.Points, func(a, b int) bool { return h.Points[a].Time < h.Points[b].Time })
	return h, nil
}
