// Package jobs holds scheduled-job definitions that pull from sources
// and write into the MySQL tables defined under model/.
//
// Every job is wrapped with RunWithLogging so each execution is recorded
// in the job_log table regardless of success or failure.
package jobs

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"gorm.io/gorm"

	"alphahunter/core/metrics"
	"alphahunter/model"
)

// RunWithLogging wraps a job function with job_log persistence and
// per-job Prometheus metrics emission (Phase G13.6.3).
//
// G14.2: optional distributed lock via RedisJobLock. When lock is
// non-nil and lockTTL > 0, the job first tries to acquire the lock;
// another pod's lock means "skip this run". Redis errors fail-open
// (run the job anyway) so cron keeps working when Redis is degraded.
//
// On entry (lock path): try lock → fail-open on err / HeldByOther
// skips the run entirely (no job_log row, no fn() call, but emit
// a "skipped" metric so dashboards see it).
//
// On entry (no lock / won lock): insert a row with status="running",
// started_at=now.
// On exit: update the row with status (success / failed),
// finished_at, records_affected, error_message; emit
// metrics.RecordJobExecution for the same execution. Release the
// lock (best-effort) so a fast-finishing job frees the lock
// before TTL expires — saves other pods from waiting.
//
// Returns the underlying err so callers can decide whether to bubble
// it up (cron will keep firing regardless).
//
// Note: error_message column is TEXT (max 65535 bytes in MySQL). We
// truncate to be safe.
//
// Metrics-vs-log write ordering: we emit Prometheus metrics BEFORE
// the log Save so a log-write failure (DB outage, etc.) cannot
// suppress the metric. Dashboards see what the job actually did,
// independent of the audit trail.
func RunWithLogging(
	db *gorm.DB,
	jobName string,
	fn func() (int, error),
	lock *RedisJobLock,
	lockTTL time.Duration,
) func() {
	return func() {
		// G14.2: try to acquire the distributed lock first.
		// Three outcomes:
		//   - Acquired: we own the lock; run the job + release
		//   - HeldByOther: skip the run; emit a "skipped" metric
		//   - Err (Redis down): fail-open; log warn + run anyway
		var lockToken string
		if lock != nil && lockTTL > 0 {
			res := lock.TryAcquire(context.Background(), jobName, lockTTL)
			switch {
			case res.Acquired:
				lockToken = res.Token
			case res.HeldByOther:
				fmt.Printf("[jobs] %s: lock held by another pod, skipping this run\n", jobName)
				metrics.RecordJobExecution(jobName, true, 0, 0)
				return
			default: // Err
				fmt.Printf("[jobs] %s: lock unavailable (%v), running anyway (fail-open)\n",
					jobName, res.Err)
			}
		}

		// Best-effort lock release. We release even on job
		// failure (defer-equivalent) so other pods don't wait
		// for TTL when the work already finished.
		if lockToken != "" {
			defer lock.Release(context.Background(), jobName, lockToken)
		}

		startedAt := time.Now()
		log := model.JobLog{
			JobName:         jobName,
			Status:          "running",
			StartedAt:       startedAt,
			RecordsAffected: 0,
		}
		if err := db.Create(&log).Error; err != nil {
			// Could not even create the log row — nothing more we can do.
			// The job still ran (fn was the caller's responsibility).
			fmt.Printf("[jobs] job_log create failed for %s: %v\n", jobName, err)
			return
		}

		records, runErr := fn()
		finishedAt := time.Now()
		elapsed := finishedAt.Sub(startedAt)

		// Emit metrics first — never let a downstream Save error
		// (DB outage, lost connection) suppress the metric
		// emission. Dashboards want to see what the job actually
		// did, independent of the audit-trail write.
		metrics.RecordJobExecution(jobName, runErr == nil, records, elapsed)

		log.FinishedAt = &finishedAt
		log.RecordsAffected = records
		if runErr != nil {
			log.Status = "failed"
			msg := runErr.Error()
			if len(msg) > 65000 {
				msg = msg[:65000] + "...(truncated)"
			}
			log.ErrorMessage = sql.NullString{String: msg, Valid: true}
		} else {
			log.Status = "success"
		}

		if err := db.Save(&log).Error; err != nil {
			fmt.Printf("[jobs] job_log update failed for %s: %v\n", jobName, err)
		}
	}
}
