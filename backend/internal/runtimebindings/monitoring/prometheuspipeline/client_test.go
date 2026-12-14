package prometheuspipeline

import (
	"strings"
	"testing"
	"time"
)

func TestPipelineQueryUsesActualScrapeFreshnessForEveryInstance(t *testing.T) {
	expression := pipelineQuery(map[string]string{"prometheus": "prometheus", "alertmanager": "alertmanager"}, 60*time.Second)
	if !strings.Contains(expression, `min by (job) (timestamp(up{job=~"alertmanager|prometheus"})) >= (time() - 60)`) {
		t.Fatal("pipeline query did not guard job health with the oldest scrape timestamp")
	}
}
