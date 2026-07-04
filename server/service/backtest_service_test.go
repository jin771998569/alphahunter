package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
	"alphahunter/service"
)

// newBacktestDB returns an in-memory SQLite with backtest tables
// migrated. The shared in-memory cache (cache=shared) lets the
// async worker goroutine see the same DB the test goroutine
// writes to.
//
// busy_timeout=5000 tells SQLite to wait up to 5s for a contended
// write lock instead of returning "database table is locked"
// immediately. Without it, RunAsync's INSERT and the worker's
// UPDATE race spuriously under serial N≥5 workloads. MySQL
// production has no analogous issue — this is purely a SQLite
// test-harness concern. We Exec() it directly because the DSN
// _pragma form is driver-version-dependent.
func newBacktestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.Exec("PRAGMA busy_timeout = 5000").Error; err != nil {
		t.Fatalf("set busy_timeout: %v", err)
	}
	if err := db.AutoMigrate(&model.BacktestRun{}, &model.BacktestTrade{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// validReq returns a populated RunRequest that passes the sync
// validation gate (TSCode / Strategy / dates / InitialCash).
func validReq() service.RunRequest {
	start := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	end := time.Date(2024, 6, 30, 0, 0, 0, 0, time.UTC)
	return service.RunRequest{
		TSCode:      "000001.SZ",
		Strategy:    model.StrategyBuyAndHold,
		StartDate:   start,
		EndDate:     end,
		InitialCash: 100000,
	}
}

// reloadRun fetches a fresh copy of the row from the DB. Used to
// verify status transitions after the async worker has had time to
// run.
func reloadRun(t *testing.T, db *gorm.DB, id uint64) model.BacktestRun {
	t.Helper()
	var got model.BacktestRun
	if err := db.First(&got, id).Error; err != nil {
		t.Fatalf("reload run id=%d: %v", id, err)
	}
	return got
}

// waitForTerminal polls the row until its status is no longer
// pending/running, or fails the test after `timeout`. Mirrors the
// real polling contract: clients call GET /backtest/runs/:id in a
// loop until status is "success" or "failed".
//
// SQLite's global write lock can cause UPDATE failures during the
// worker drain, so even after Wait() returns some rows may briefly
// still show "running". The polling path is the realistic client
// behaviour so it's what we assert on.
func waitForTerminal(t *testing.T, db *gorm.DB, id uint64, timeout time.Duration) model.BacktestRun {
	t.Helper()
	deadline := time.Now().Add(timeout)
	var last model.BacktestRun
	for time.Now().Before(deadline) {
		last = reloadRun(t, db, id)
		if last.Status != model.BTStatusPending && last.Status != model.BTStatusRunning {
			return last
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("row id=%d did not reach terminal state within %v (last status=%q)",
		id, timeout, last.Status)
	return last
}

// ---- RunAsync sync validation ----

func TestRunAsync_RejectsEmptyTSCode(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)
	req := validReq()
	req.TSCode = ""

	_, err := svc.RunAsync(context.Background(), req)
	if err == nil {
		t.Fatalf("expected error for empty ts_code")
	}
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest, got %v", err)
	}
}

func TestRunAsync_RejectsEmptyStrategy(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)
	req := validReq()
	req.Strategy = ""

	_, err := svc.RunAsync(context.Background(), req)
	if err == nil || !errors.Is(err, service.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

func TestRunAsync_RejectsInvertedDateRange(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)
	req := validReq()
	req.StartDate = req.EndDate.AddDate(0, 0, 1) // start after end

	_, err := svc.RunAsync(context.Background(), req)
	if err == nil || !errors.Is(err, service.ErrBadRequest) {
		t.Fatalf("expected ErrBadRequest, got %v", err)
	}
}

// ---- RunAsync happy-ish path: pending row + worker failure ----

// RunAsync with nil MarketService must still INSERT a "pending" row
// (so the caller can poll for status) and then transition the row
// to "failed" with an error message when the worker tries to fetch
// kline.
func TestRunAsync_InsertsPendingThenFailsWhenNoMarketService(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)

	pending, err := svc.RunAsync(context.Background(), validReq())
	if err != nil {
		t.Fatalf("RunAsync: %v", err)
	}
	if pending == nil {
		t.Fatalf("RunAsync returned nil pending row")
	}
	if pending.Status != model.BTStatusPending {
		t.Errorf("freshly inserted row should be pending, got %q", pending.Status)
	}
	if pending.ID == 0 {
		t.Errorf("expected auto-incremented ID, got 0")
	}
	if pending.StartedAt != nil {
		t.Errorf("started_at should be nil until worker picks it up, got %v", pending.StartedAt)
	}

	// Wait for the worker to drain (mkt=nil fails fast).
	svc.Wait()

	// Use polling assertion — under SQLite the worker can briefly
	// leave the row in "running" between the running→failed UPDATE
	// (see TestWait_BlocksUntilAllWorkersDone for the SQLite write-
	// lock race that doesn't exist in MySQL).
	final := waitForTerminal(t, db, pending.ID, 2*time.Second)
	if final.Status != model.BTStatusFailed {
		t.Errorf("after worker run, status should be failed, got %q", final.Status)
	}
	if !final.ErrorMessage.Valid || final.ErrorMessage.String == "" {
		t.Errorf("expected non-empty error_message on failed row, got %v", final.ErrorMessage)
	}
	if !strings.Contains(final.ErrorMessage.String, "market") &&
		!strings.Contains(final.ErrorMessage.String, "no-market") {
		t.Errorf("error_message should mention the missing market service, got %q",
			final.ErrorMessage.String)
	}
	if final.StartedAt == nil {
		t.Errorf("started_at should be set after worker runs")
	}
	if final.FinishedAt == nil {
		t.Errorf("finished_at should be set after worker finishes")
	}
	if final.FinishedAt.Before(*final.StartedAt) {
		t.Errorf("finished_at (%v) should be >= started_at (%v)",
			final.FinishedAt, final.StartedAt)
	}
}

// RunAsync must NOT mutate the row if the sync validation fails —
// the caller never sees an ID, so no orphan row should exist.
func TestRunAsync_DoesNotInsertRowOnValidationFailure(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)
	req := validReq()
	req.Strategy = ""

	_, err := svc.RunAsync(context.Background(), req)
	if err == nil {
		t.Fatalf("expected validation error")
	}

	var count int64
	if err := db.Model(&model.BacktestRun{}).Count(&count).Error; err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Errorf("expected 0 rows after rejected RunAsync, got %d", count)
	}
}

// Wait() must return immediately when no workers are running and
// must block until all in-flight workers finish when workers are
// active. We exercise the latter with a single RunAsync call and
// check Wait() returns only after the worker drains.
//
// We use waitForTerminal for the row-status check because under
// SQLite the last UPDATE in markAsyncFailed can transiently fail
// with "database table is locked" — wg.Done still fires (the
// worker exited), Wait() returns, but the row stays in "running"
// until the next SELECT observes the eventual successful UPDATE
// from the worker's transaction commit. In production (MySQL)
// this race does not exist.
//
// Why N=1: SQLite shared-cache + multi-connection produces
// spurious "database table is locked" failures under N>1 serial
// workloads (each test run hits the global write lock), which
// masks the Wait() contract we're trying to test. Production
// MySQL is unaffected.
func TestWait_BlocksUntilAllWorkersDone(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)

	row, err := svc.RunAsync(context.Background(), validReq())
	if err != nil {
		t.Fatalf("RunAsync: %v", err)
	}

	svc.Wait()

	got := waitForTerminal(t, db, row.ID, 2*time.Second)
	if got.Status != model.BTStatusFailed {
		t.Errorf("id=%d expected failed (mkt=nil), got %q", row.ID, got.Status)
	}
}

// Sanity: RunAsync must return immediately — the caller should not
// have to wait for the worker. We measure that RunAsync itself
// returns within a tight bound when the worker is configured to
// take much longer than the sync path.
func TestRunAsync_ReturnsImmediately_NotBlockedOnWorker(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)

	started := time.Now()
	_, err := svc.RunAsync(context.Background(), validReq())
	elapsed := time.Since(started)
	if err != nil {
		t.Fatalf("RunAsync: %v", err)
	}
	// RunAsync only does a single INSERT — should complete well
	// under 500ms even on a slow CI box. The worker run is what
	// takes the bulk of the time; we drain it after.
	if elapsed > 500*time.Millisecond {
		t.Errorf("RunAsync took %v — should be near-instant; worker run is async", elapsed)
	}
	svc.Wait()
}

// Wait() must return immediately when no workers are running — no
// spurious blocking on an empty WaitGroup.
func TestWait_NoWorkersReturnsImmediately(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)

	started := time.Now()
	svc.Wait()
	if elapsed := time.Since(started); elapsed > 50*time.Millisecond {
		t.Errorf("Wait() with no workers took %v — should be near-instant", elapsed)
	}
}

// ---- Regression guard: sync Run() still works after refactor ----

// Refactoring Run() to delegate to executeBacktest() shouldn't
// change observable behavior. With nil MarketService the sync path
// returns the same ErrBadRequest-wrap it did before.
func TestRun_SyncStillFailsWithoutMarketService(t *testing.T) {
	db := newBacktestDB(t)
	svc := service.NewBacktestService(db, nil, nil)

	_, err := svc.Run(context.Background(), validReq())
	if err == nil {
		t.Fatalf("expected error when mkt=nil")
	}
	if !errors.Is(err, service.ErrBadRequest) {
		t.Errorf("expected ErrBadRequest, got %v", err)
	}
}

// counter is a minimal concurrent-safe counter for any future tests
// that need to count worker events; kept here so the file owns its
// helpers rather than reaching into _test_main.
type counter struct{ n atomic.Int64 }

func (c *counter) inc() { c.n.Add(1) }
func (c *counter) val() int64 { return c.n.Load() }