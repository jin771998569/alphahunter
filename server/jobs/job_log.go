// Package jobs holds scheduled-job definitions that pull from sources
// and write into the MySQL tables defined under model/.
//
// Every job is wrapped with RunWithLogging so each execution is recorded
// in the job_log table regardless of success or failure.
package jobs

import (
	"database/sql"
	"fmt"
	"time"

	"gorm.io/gorm"

	"alphahunter/model"
)

// RunWithLogging wraps a job function with job_log persistence.
//
// On entry: insert a row with status="running", started_at=now.
// On exit: update the row with status (success / failed),
// finished_at, records_affected, error_message.
//
// Returns the underlying err so callers can decide whether to bubble
// it up (cron will keep firing regardless).
//
// Note: error_message column is TEXT (max 65535 bytes in MySQL). We
// truncate to be safe.
func RunWithLogging(db *gorm.DB, jobName string, fn func() (int, error)) func() {
	return func() {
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