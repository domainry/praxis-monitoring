package selfmonitoring

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	monitoringdomain "github.com/domainry/praxis-monitoring/internal/domain/monitoring"
)

const (
	defaultMaxHistogramSeries = 64
	hardMaxHistogramSeries    = 256
	maxHistogramBuckets       = 32
)

var ErrInvalidHistogramSpec = errors.New("histogram specification is invalid")

var (
	openMetricsNamePattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{1,127}$`)
	openMetricsUnitPattern   = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)
	histogramLabelValPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:/-]{0,63}$`)
)

var allowedHistogramLabelKeys = map[string]struct{}{
	"method":       {},
	"operation":    {},
	"outcome":      {},
	"route":        {},
	"status_class": {},
}

type histogramSeries struct {
	labels     []monitoringdomain.HistogramLabel
	counts     []uint64
	totalCount uint64
	sum        float64
	exemplars  []*monitoringdomain.TraceExemplar
}

type ExemplarHistogram struct {
	name      string
	help      string
	unit      string
	buckets   []float64
	maxSeries int

	mu     sync.RWMutex
	series map[string]*histogramSeries
}

func DefaultDurationBuckets() []float64 {
	return []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}
}

func NewHTTPDurationHistogram() (*ExemplarHistogram, error) {
	return NewExemplarHistogram(
		"praxis_monitoring_http_request_duration_seconds",
		"HTTP request duration in seconds for praxis-monitoring.",
		"seconds",
		DefaultDurationBuckets(),
		128,
	)
}

func NewExemplarHistogram(name, help, unit string, buckets []float64, maxSeries int) (*ExemplarHistogram, error) {
	if !openMetricsNamePattern.MatchString(name) {
		return nil, ErrInvalidHistogramSpec
	}
	help = strings.TrimSpace(help)
	if help == "" || strings.ContainsAny(help, "\r\n") {
		return nil, ErrInvalidHistogramSpec
	}
	if unit != "" {
		if !openMetricsUnitPattern.MatchString(unit) || !strings.HasSuffix(name, "_"+unit) {
			return nil, ErrInvalidHistogramSpec
		}
	}
	if len(buckets) == 0 || len(buckets) > maxHistogramBuckets {
		return nil, ErrInvalidHistogramSpec
	}
	copiedBuckets := make([]float64, len(buckets))
	for index, bound := range buckets {
		if math.IsNaN(bound) || math.IsInf(bound, 0) || bound <= 0 {
			return nil, ErrInvalidHistogramSpec
		}
		if index > 0 && bound <= buckets[index-1] {
			return nil, ErrInvalidHistogramSpec
		}
		copiedBuckets[index] = bound
	}
	if maxSeries <= 0 {
		maxSeries = defaultMaxHistogramSeries
	}
	if maxSeries > hardMaxHistogramSeries {
		maxSeries = hardMaxHistogramSeries
	}
	return &ExemplarHistogram{
		name:      name,
		help:      help,
		unit:      unit,
		buckets:   copiedBuckets,
		maxSeries: maxSeries,
		series:    make(map[string]*histogramSeries),
	}, nil
}

func (histogram *ExemplarHistogram) Observe(labels []monitoringdomain.HistogramLabel, value float64, trace *monitoringdomain.TraceContext, observedAt time.Time) bool {
	if histogram == nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return false
	}
	normalized, seriesKey, ok := normalizeHistogramLabels(labels)
	if !ok {
		return false
	}
	if observedAt.IsZero() {
		observedAt = time.Now().UTC()
	} else {
		observedAt = observedAt.UTC()
	}

	histogram.mu.Lock()
	defer histogram.mu.Unlock()

	entry, exists := histogram.series[seriesKey]
	if !exists {
		if len(histogram.series) >= histogram.maxSeries {
			return false
		}
		entry = &histogramSeries{
			labels:    normalized,
			counts:    make([]uint64, len(histogram.buckets)),
			exemplars: make([]*monitoringdomain.TraceExemplar, len(histogram.buckets)+1),
		}
		histogram.series[seriesKey] = entry
	}

	tightestBucket := len(histogram.buckets)
	for index, bound := range histogram.buckets {
		if value <= bound {
			entry.counts[index]++
			if tightestBucket == len(histogram.buckets) {
				tightestBucket = index
			}
		}
	}
	entry.totalCount++
	entry.sum += value

	if trace != nil && trace.Sampled && trace.Validate() == nil {
		exemplar := monitoringdomain.TraceExemplar{
			TraceID:    trace.TraceID,
			SpanID:     trace.SpanID,
			Value:      value,
			ObservedAt: observedAt,
		}
		if exemplar.Validate() == nil {
			entry.exemplars[tightestBucket] = &exemplar
		}
	}
	return true
}

func (histogram *ExemplarHistogram) WriteOpenMetrics(writer io.Writer) error {
	if histogram == nil || writer == nil {
		return ErrInvalidHistogramSpec
	}

	histogram.mu.RLock()
	keys := make([]string, 0, len(histogram.series))
	for key := range histogram.series {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	var output bytes.Buffer
	_, _ = fmt.Fprintf(&output, "# HELP %s %s\n", histogram.name, histogram.help)
	_, _ = fmt.Fprintf(&output, "# TYPE %s histogram\n", histogram.name)
	if histogram.unit != "" {
		_, _ = fmt.Fprintf(&output, "# UNIT %s %s\n", histogram.name, histogram.unit)
	}

	for _, key := range keys {
		entry := histogram.series[key]
		baseLabels := formatHistogramLabels(entry.labels)
		for index, bound := range histogram.buckets {
			bucketLabels := appendBucketBoundLabel(baseLabels, strconv.FormatFloat(bound, 'g', -1, 64))
			_, _ = fmt.Fprintf(&output, "%s_bucket{%s} %d", histogram.name, bucketLabels, entry.counts[index])
			if entry.exemplars[index] != nil {
				if formatted, err := entry.exemplars[index].FormatOpenMetrics(); err == nil {
					_, _ = fmt.Fprintf(&output, " %s", formatted)
				}
			}
			_, _ = output.WriteString("\n")
		}
		infLabels := appendBucketBoundLabel(baseLabels, "+Inf")
		_, _ = fmt.Fprintf(&output, "%s_bucket{%s} %d", histogram.name, infLabels, entry.totalCount)
		if entry.exemplars[len(histogram.buckets)] != nil {
			if formatted, err := entry.exemplars[len(histogram.buckets)].FormatOpenMetrics(); err == nil {
				_, _ = fmt.Fprintf(&output, " %s", formatted)
			}
		}
		_, _ = output.WriteString("\n")

		if baseLabels != "" {
			_, _ = fmt.Fprintf(&output, "%s_count{%s} %d\n", histogram.name, baseLabels, entry.totalCount)
			_, _ = fmt.Fprintf(&output, "%s_sum{%s} %s\n", histogram.name, baseLabels, strconv.FormatFloat(entry.sum, 'g', -1, 64))
		} else {
			_, _ = fmt.Fprintf(&output, "%s_count %d\n", histogram.name, entry.totalCount)
			_, _ = fmt.Fprintf(&output, "%s_sum %s\n", histogram.name, strconv.FormatFloat(entry.sum, 'g', -1, 64))
		}
	}
	histogram.mu.RUnlock()

	_, err := writer.Write(output.Bytes())
	return err
}

func normalizeHistogramLabels(labels []monitoringdomain.HistogramLabel) ([]monitoringdomain.HistogramLabel, string, bool) {
	if len(labels) > len(allowedHistogramLabelKeys) {
		return nil, "", false
	}
	copied := make([]monitoringdomain.HistogramLabel, len(labels))
	seen := make(map[string]struct{}, len(labels))
	for index, label := range labels {
		if _, allowed := allowedHistogramLabelKeys[label.Key]; !allowed {
			return nil, "", false
		}
		if _, duplicate := seen[label.Key]; duplicate {
			return nil, "", false
		}
		if !histogramLabelValPattern.MatchString(label.Value) {
			return nil, "", false
		}
		seen[label.Key] = struct{}{}
		copied[index] = label
	}
	sort.Slice(copied, func(left, right int) bool {
		return copied[left].Key < copied[right].Key
	})
	return copied, formatHistogramLabels(copied), true
}

func formatHistogramLabels(labels []monitoringdomain.HistogramLabel) string {
	if len(labels) == 0 {
		return ""
	}
	var builder strings.Builder
	for index, label := range labels {
		if index > 0 {
			builder.WriteByte(',')
		}
		builder.WriteString(label.Key)
		builder.WriteByte('=')
		builder.WriteString(strconv.Quote(label.Value))
	}
	return builder.String()
}

func appendBucketBoundLabel(baseLabels, leValue string) string {
	if baseLabels == "" {
		return `le=` + strconv.Quote(leValue)
	}
	return baseLabels + `,le=` + strconv.Quote(leValue)
}
