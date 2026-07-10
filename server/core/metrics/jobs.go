package metrics

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Per-job metrics surface for the cron scheduler (Phase G13.6.3).
//
// Every metric is keyed by "job" (the job_name string from
// config.scheduler.jobs[i].name — e.g. "kline_sync",
// "stock_list_sync", "daily_analysis"). Job names are a fixed,
// operator-controlled enum (7 entries in stock config.yaml),
// so cardinality is bounded at config-declared jobs. Adding a
// new job in config.yaml automatically creates a new label
// series on first run — no code change required.
//
// All counters / gauges are package-level and ALWAYS registered
// (in init()). When config.metrics.enabled=false the /metrics
// endpoint is not mounted, so emission is a no-op cost (~one
// atomic add) per scheduled-job execution. We do NOT gate
// emission on the flag — gating would mean jobs.RunWithLogging
// has to read config and check, which complicates the call site
// and adds a branch on every job invocation.
//
// Emitted series:
//
//	job_runs_total                  counter {job, status}
//	job_last_duration_seconds       gauge   {job}
//	job_last_run_timestamp_seconds  gauge   {job}
//	job_records_processed_total     counter {job}
//	job_consecutive_failures        gauge   {job}
//
// Status values: "success" | "failed". Anything else would
// indicate a programming error in jobs.RunWithLogging and
// surfaces as a stray label value on dashboards.
var (
	// JobRunsTotal counts every scheduled-job execution.
	// "status" is "success" when the wrapped fn returned nil
	// error, "failed" otherwise.
	JobRunsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "job_runs_total",
			Help: "Total scheduled-job executions, partitioned by job name and outcome (success/failed).",
		},
		[]string{"job", "status"},
	)

	// JobDurationSeconds is the wall time of the most recent
	// execution. Gauge (not histogram) because per-job
	// distribution is rarely needed and a single "last duration"
	// number is what most dashboards want.
	JobDurationSeconds = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "job_last_duration_seconds",
			Help: "Wall time in seconds of the most recent execution of each job.",
		},
		[]string{"job"},
	)

	// JobLastRunTimestampSeconds is the Unix epoch (seconds) at
	// which the most recent execution of the job completed.
	// Useful for "alert if job X hasn't run in 2h" rules — pair
	// with `time() - job_last_run_timestamp_seconds` in PromQL.
	JobLastRunTimestamp = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "job_last_run_timestamp_seconds",
			Help: "Unix timestamp (seconds) of the most recent execution completion of each job.",
		},
		[]string{"job"},
	)

	// JobRecordsTotal is the cumulative row count processed by
	// each job (sum of records_affected across all runs).
	// Helps spot a job whose per-run record count silently
	// trends to zero (e.g. the upstream is returning empty
	// pages).
	JobRecordsTotal = prometheus.NewCounterVec(
		prometheus.CounterOpts{
			Name: "job_records_processed_total",
			Help: "Cumulative number of rows processed by each job across all runs.",
		},
		[]string{"job"},
	)

	// JobConsecutiveFailures tracks how many failed runs have
	// happened since the last success. Increments on each
	// failure, resets to 0 on success. Standard "flapping
	// detector" gauge: alert on `job_consecutive_failures > 3`.
	JobConsecutiveFailures = prometheus.NewGaugeVec(
		prometheus.GaugeOpts{
			Name: "job_consecutive_failures",
			Help: "Number of consecutive failed runs of each job since the last success. Resets to 0 on success.",
		},
		[]string{"job"},
	)
)

func init() {
	Registry.MustRegister(
		JobRunsTotal,
		JobDurationSeconds,
		JobLastRunTimestamp,
		JobRecordsTotal,
		JobConsecutiveFailures,
	)
}

// RecordJobExecution emits the per-job metric set for one
// execution. Called by jobs.RunWithLogging after the wrapped fn
// returns; exposed here so metrics package tests can drive the
// emission without spinning up GORM.
//
// Parameters:
//
//	jobName — same string used in scheduler.Register / job_log.job_name
//	success — true iff fn returned nil error
//	records — return value of fn (rows affected, etc.). 0 if fn
//	          didn't touch the DB or returned early on error.
//	elapsed — wall-clock duration of the fn call. Stored as
//	          job_last_duration_seconds.
//
// Concurrency: GaugeVec / CounterVec are safe for concurrent
// Inc / Add / Set across goroutines. The Scheduler itself runs
// jobs serially per goroutine (robfig/cron uses one worker per
// trigger), but the helper is safe to call from anywhere.
func RecordJobExecution(jobName string, success bool, records int, elapsed time.Duration) {
	status := "success"
	if !success {
		status = "failed"
	}
	JobRunsTotal.WithLabelValues(jobName, status).Inc()
	JobDurationSeconds.WithLabelValues(jobName).Set(elapsed.Seconds())
	JobLastRunTimestamp.WithLabelValues(jobName).Set(float64(time.Now().Unix()))
	JobRecordsTotal.WithLabelValues(jobName).Add(float64(records))
	if !success {
		JobConsecutiveFailures.WithLabelValues(jobName).Inc()
	} else {
		JobConsecutiveFailures.WithLabelValues(jobName).Set(0)
	}
}
