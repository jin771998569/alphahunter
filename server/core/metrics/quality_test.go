package metrics

import (
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"
)

func counterValue(t *testing.T, counter *prometheus.CounterVec, labels ...string) float64 {
	t.Helper()
	return testutil.ToFloat64(counter.WithLabelValues(labels...))
}

func TestQualityMetrics_RecordBoundedLabels(t *testing.T) {
	QualityRowsTotal.Reset()
	QualityRejectedTotal.Reset()

	RecordQualityAccepted("kline", 1)
	RecordQualityRejected("kline", "invalid_row", 1)

	if got := counterValue(t, QualityRowsTotal, "kline", "accepted"); got != 1 {
		t.Fatalf("accepted=%v, want 1", got)
	}
	if got := counterValue(t, QualityRowsTotal, "kline", "rejected"); got != 1 {
		t.Fatalf("rejected=%v, want 1", got)
	}
	if got := counterValue(t, QualityRejectedTotal, "kline", "invalid_row"); got != 1 {
		t.Fatalf("invalid_row=%v, want 1", got)
	}
}

func TestSourceRetryMetric_Record(t *testing.T) {
	SourceRetryTotal.Reset()
	RecordSourceRetry("akshare", "GetURL")
	if got := counterValue(t, SourceRetryTotal, "akshare", "GetURL"); got != 1 {
		t.Fatalf("retry=%v, want 1", got)
	}
}
