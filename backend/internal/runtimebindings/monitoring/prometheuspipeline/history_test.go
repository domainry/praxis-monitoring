package prometheuspipeline

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	domain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

func TestHistoryWindows(t *testing.T) {
	for _, tc := range []struct {
		window      string
		step, count int64
	}{{"24h", 300, 288}, {"7d", 1800, 336}} {
		t.Run(tc.window, func(t *testing.T) {
			now := time.Unix(1800000000, 0)
			start := now.Unix() - (tc.count-1)*tc.step
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.Path != "/api/v1/query_range" || r.FormValue("step") != strconv.FormatInt(tc.step, 10) ||
					r.FormValue("start") != strconv.FormatInt(start, 10) || !strings.Contains(r.FormValue("query"), "domainry_owner_status") {
					t.Error("unexpected history request")
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"status":"1"},"values":[[%d,"2"]]},{"metric":{"status":"0"},"values":[[%d,"4"],[%d,"5"]]}]}}`, now.Unix(), start, now.Unix())
			}))
			defer srv.Close()
			endpoint, _ := url.Parse(srv.URL)
			c := Client{profiles: map[string]profile{"local": {endpoint: endpoint, httpClient: srv.Client()}}}
			if _, err := c.History(context.Background(), "other", tc.window, now); !errors.Is(err, domain.ErrNotConfigured) {
				t.Fatal("cross-tenant request")
			}
			if _, err := c.History(context.Background(), "local", "30d", now); err == nil {
				t.Fatal("unbounded input")
			}
			h, err := c.History(context.Background(), "local", tc.window, now)
			if err != nil || len(h.Points) != 2 || h.Points[0].Time != start || h.Points[1].Healthy != 5 || h.Points[1].Degraded != 2 {
				t.Fatalf("incorrect merge or missing samples filled: %+v %v", h, err)
			}
		})
	}
}

func TestHistoryRejectsInvalidData(t *testing.T) {
	h := domain.History{Start: 300, End: 900, Step: 300}
	for _, pairs := range []string{`[600,"NaN"]`, `[300,"1"],[300,"2"]`, `[1000,"2"]`, `[301,"2"]`, `[300,"-1"]`} {
		raw := `{"status":"success","data":{"resultType":"matrix","result":[{"metric":{"status":"1"},"values":[` + pairs + `]}]}}`
		if _, err := parseHistory([]byte(raw), h); err == nil {
			t.Errorf("accepted %s", pairs)
		}
	}
}
