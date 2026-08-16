package metrics

import "github.com/prometheus/client_golang/prometheus"

// Quality metrics intentionally use only fixed domain, status and reason
// labels. Stock codes and upstream response text must never become labels.
var (
	SourceRetryTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "source_retry_total",
			Help: "Transient source retry attempts, partitioned by provider and operation.",
		},
		[]string{"source", "operation"},
	)
	QualityRowsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "source_quality_rows_total",
			Help: "Rows accepted or rejected by ingestion quality gates, partitioned by domain and status.",
		},
		[]string{"domain", "status"},
	)
	QualityRejectedTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "source_quality_rejected_total",
			Help: "Rows rejected by ingestion quality gates, partitioned by domain and fixed reason.",
		},
		[]string{"domain", "reason"},
	)
)

func init() {
	Registry.MustRegister(SourceRetryTotal, QualityRowsTotal, QualityRejectedTotal)
}

func RecordSourceRetry(sourceName, operation string) {
	SourceRetryTotal.WithLabelValues(sourceName, operation).Inc()
}

func RecordQualityAccepted(domain string, count int) {
	if count > 0 {
		QualityRowsTotal.WithLabelValues(domain, "accepted").Add(float64(count))
	}
}

func RecordQualityRejected(domain, reason string, count int) {
	if count > 0 {
		QualityRowsTotal.WithLabelValues(domain, "rejected").Add(float64(count))
		QualityRejectedTotal.WithLabelValues(domain, reason).Add(float64(count))
	}
}
