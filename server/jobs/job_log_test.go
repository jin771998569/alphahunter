package jobs_test

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/initialize"
	"alphahunter/jobs"
	"alphahunter/model"
)

func TestMain(m *testing.M) {
	// Tests run from server/jobs/ by default. chdir up so Viper finds
	// config.yaml in server/.
	if err := os.Chdir(".."); err != nil {
		panic(fmt.Errorf("chdir: %w", err))
	}
	initialize.InitConfig()
	initialize.InitLogger()
	initialize.InitGorm()
	if global.AH_DB == nil {
		panic("AH_DB not initialized; cannot run job_log tests")
	}
	// AutoMigrate every persistent model so the suite is self-
	// contained — same helper main.go bootstraps (G13 fix follow-up).
	// Without this, RunWithLogging writes into `job_log` which doesn't
	// exist on a freshly-wiped DB and TestRunWithLogging_*_X all fail
	// with Table 'alphahunter.job_log' doesn't exist.
	if err := model.MigrateAll(global.AH_DB); err != nil {
		panic(fmt.Errorf("automigrate: %w", err))
	}
	os.Exit(m.Run())
}

func TestRunWithLogging_Success(t *testing.T) {
	if global.AH_DB == nil {
		t.Skip("AH_DB not initialized")
	}

	jobName := uniqueJobName("success")
	jobs.RunWithLogging(global.AH_DB, jobName, func() (int, error) {
		return 42, nil
	}, nil, 0)()

	log := latestJobLog(t, global.AH_DB, jobName)
	if log.Status != "success" {
		t.Errorf("expected status=success, got %q", log.Status)
	}
	if log.RecordsAffected != 42 {
		t.Errorf("expected records=42, got %d", log.RecordsAffected)
	}
	if log.FinishedAt == nil {
		t.Error("FinishedAt should be set")
	}
	if log.ErrorMessage.Valid {
		t.Errorf("ErrorMessage should be empty on success, got %q", log.ErrorMessage.String)
	}
}

func TestRunWithLogging_Failure(t *testing.T) {
	if global.AH_DB == nil {
		t.Skip("AH_DB not initialized")
	}

	jobName := uniqueJobName("failure")
	wantErr := errors.New("upstream timed out")
	jobs.RunWithLogging(global.AH_DB, jobName, func() (int, error) {
		return 0, wantErr
	}, nil, 0)()

	log := latestJobLog(t, global.AH_DB, jobName)
	if log.Status != "failed" {
		t.Errorf("expected status=failed, got %q", log.Status)
	}
	if !log.ErrorMessage.Valid {
		t.Fatal("ErrorMessage should be set on failure")
	}
	if log.ErrorMessage.String != "upstream timed out" {
		t.Errorf("unexpected error message: %q", log.ErrorMessage.String)
	}
}

func TestRunWithLogging_TruncatesLongError(t *testing.T) {
	if global.AH_DB == nil {
		t.Skip("AH_DB not initialized")
	}

	jobName := uniqueJobName("truncate")
	longMsg := make([]byte, 70000)
	for i := range longMsg {
		longMsg[i] = 'x'
	}
	jobs.RunWithLogging(global.AH_DB, jobName, func() (int, error) {
		return 0, errors.New(string(longMsg))
	}, nil, 0)()

	log := latestJobLog(t, global.AH_DB, jobName)
	if !log.ErrorMessage.Valid {
		t.Fatal("ErrorMessage should be set")
	}
	if len(log.ErrorMessage.String) > 65500 {
		t.Errorf("error message should be truncated, got len=%d", len(log.ErrorMessage.String))
	}
}

func TestRunWithLogging_RunningRowCreatedFirst(t *testing.T) {
	if global.AH_DB == nil {
		t.Skip("AH_DB not initialized")
	}

	jobName := uniqueJobName("running")

	// Verify the started_at is captured BEFORE the wrapped fn runs.
	// MySQL DATETIME has 1-second precision by default, so we compare
	// at second granularity to avoid false negatives on rounding.
	var startedBefore time.Time
	jobs.RunWithLogging(global.AH_DB, jobName, func() (int, error) {
		startedBefore = time.Now()
		return 0, nil
	}, nil, 0)()

	log := latestJobLog(t, global.AH_DB, jobName)
	if log.StartedAt.IsZero() {
		t.Error("StartedAt should be set")
	}
	// Compare at second granularity (MySQL DATETIME precision). MySQL
	// rounds sub-second values to the nearest second on insert
	// (DATETIME without fractional seconds precision), so allow up to
	// a 1s forward drift between captured StartedAt and fn's time.Now().
	logSec := log.StartedAt.Truncate(time.Second)
	fnSec := startedBefore.Truncate(time.Second)
	if logSec.After(fnSec.Add(time.Second)) {
		t.Errorf("StartedAt (%v) should be <= fn start time +1s rounding drift (%v)", logSec, fnSec)
	}
}

// ---- helpers ----

// latestJobLog returns the most recent job_log row with the given name.
func latestJobLog(t *testing.T, db *gorm.DB, name string) model.JobLog {
	t.Helper()
	var log model.JobLog
	if err := db.Where("job_name = ?", name).Order("started_at DESC").First(&log).Error; err != nil {
		t.Fatalf("query job_log for %q failed: %v", name, err)
	}
	return log
}

// uniqueJobName builds a unique test-only job name so re-runs don't
// collide on the (job_name, started_at) index. We use ns timestamp +
// short random.
func uniqueJobName(prefix string) string {
	return fmt.Sprintf("test_%s_%d", prefix, time.Now().UnixNano())
}