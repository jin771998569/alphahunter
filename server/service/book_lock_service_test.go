package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
)

// bookLockTestDB is the G18.10 cleanup companion to
// extraSignalsTestDB: it migrates the book_lock_signal
// table on top of the depth_snapshot baseline. We keep
// these helpers separate so existing extra_signals
// tests don't pick up an unused table; the book_lock
// tests do not need imbalance/spread migrations.
func bookLockTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:book_lock_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.DepthSnapshot{},
		&model.BookLockSignal{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func newBookLockSvc(t *testing.T, db *gorm.DB) *BookLockSignalService {
	t.Helper()
	return NewBookLockSignalService(db, zap.NewNop(), PankouSignalConfig{})
}

// TestBookLock_CrossedBook verifies that bid > ask
// produces a `crossed` lock_type row (the G18.10 cleanup
// first-class event for the L1 crossed state).
func TestBookLock_CrossedBook(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	res, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00), now)
	if err != nil {
		t.Fatalf("DetectAndWrite: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted", res.Action)
	}
	if res.SignalID == 0 {
		t.Error("SignalID = 0, want real id")
	}
	var row model.BookLockSignal
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.LockType != model.BookLockTypeCrossed {
		t.Errorf("LockType = %q, want %q", row.LockType, model.BookLockTypeCrossed)
	}
	if row.TSCode != "X.SH" {
		t.Errorf("TSCode = %q, want X.SH", row.TSCode)
	}
}

// TestBookLock_LockedBook verifies bid == ask produces
// a `locked` lock_type (the second G18.10 cleanup event
// class — pre-open / 涨跌停 / 停牌 case).
func TestBookLock_LockedBook(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	res, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.00), now)
	if err != nil {
		t.Fatalf("DetectAndWrite: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted", res.Action)
	}
	var row model.BookLockSignal
	if err := db.First(&row).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if row.LockType != model.BookLockTypeLocked {
		t.Errorf("LockType = %q, want %q", row.LockType, model.BookLockTypeLocked)
	}
}

// TestBookLock_NormalBook verifies the normal tradeable
// state (ask > bid) does NOT write a row.
func TestBookLock_NormalBook(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	res, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(100.00), now)
	if err != nil {
		t.Fatalf("DetectAndWrite: %v", err)
	}
	if res.Action != "below_threshold" {
		t.Errorf("Action = %q, want below_threshold", res.Action)
	}
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 0 {
		t.Errorf("expected 0 rows inserted, got %d", cnt)
	}
}

// TestBookLock_FeedGlitch verifies that bid=0 or ask=0
// is treated as a data-feed glitch and skipped (no row).
// The G18.10 cleanup explicitly does NOT classify this
// as "unknown" lock — that would spam a row every tick
// when the feed drops; we just skip.
func TestBookLock_FeedGlitch(t *testing.T) {
	cases := []struct {
		name string
		bid  decimal.Decimal
		ask  decimal.Decimal
	}{
		{"bid=0", decimal.Zero, decimal.NewFromFloat(100.00)},
		{"ask=0", decimal.NewFromFloat(100.00), decimal.Zero},
		{"both=0", decimal.Zero, decimal.Zero},
		{"negative bid", decimal.NewFromFloat(-1.00), decimal.NewFromFloat(100.00)},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := bookLockTestDB(t)
			now := time.Now()
			svc := newBookLockSvc(t, db)
			res, err := svc.DetectAndWrite(context.Background(), "X.SH",
				c.bid, c.ask, now)
			if err != nil {
				t.Fatalf("DetectAndWrite: %v", err)
			}
			if res.Action != "below_threshold" {
				t.Errorf("Action = %q, want below_threshold", res.Action)
			}
			if res.Note == "" {
				t.Error("Note empty, want glitch description")
			}
		})
	}
}

// TestBookLock_Dedup verifies the 30s dedup window
// suppresses spam: the second call within the window
// returns `deduped` without writing a row.
func TestBookLock_Dedup(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	res1, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00), now)
	if err != nil {
		t.Fatalf("DetectAndWrite1: %v", err)
	}
	if res1.Action != "inserted" {
		t.Fatalf("DetectAndWrite1 Action = %q, want inserted", res1.Action)
	}
	// 5s later — well within 30s window
	res2, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		now.Add(5*time.Second))
	if err != nil {
		t.Fatalf("DetectAndWrite2: %v", err)
	}
	if res2.Action != "deduped" {
		t.Errorf("DetectAndWrite2 Action = %q, want deduped", res2.Action)
	}
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 1 {
		t.Errorf("expected 1 row, got %d", cnt)
	}
}

// TestBookLock_DedupRespectsWindow verifies that a
// call outside the dedup window does write a new row.
// Same as TestImbalance_Dedup boundary check.
func TestBookLock_DedupRespectsWindow(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	res1, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00), now)
	if err != nil {
		t.Fatalf("DetectAndWrite1: %v", err)
	}
	if res1.Action != "inserted" {
		t.Fatalf("DetectAndWrite1 Action = %q, want inserted", res1.Action)
	}
	// 31s later — outside 30s window
	res2, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		now.Add(31*time.Second))
	if err != nil {
		t.Fatalf("DetectAndWrite2: %v", err)
	}
	if res2.Action != "inserted" {
		t.Errorf("DetectAndWrite2 Action = %q, want inserted (past dedup window)", res2.Action)
	}
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 2 {
		t.Errorf("expected 2 rows, got %d", cnt)
	}
}

// TestBookLock_NoDedupWhenZero verifies that
// dedupSeconds=0 disables dedup entirely. Useful for
// the rare admin-UI manual trigger that wants every
// detection.
func TestBookLock_NoDedupWhenZero(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	// G22.8: disable the per-tick dedup for this test by
	// setting svc.dedupSeconds = 0 (sister to the const
	// dedupSeconds=0 path that used to live in the test
	// signature). 3 calls 1s apart should all write.
	svc.dedupSeconds = 0
	for i := 0; i < 3; i++ {
		res, err := svc.DetectAndWrite(context.Background(), "X.SH",
			decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
			now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatalf("DetectAndWrite[%d]: %v", i, err)
		}
		if res.Action != "inserted" {
			t.Errorf("DetectAndWrite[%d] Action = %q, want inserted", i, res.Action)
		}
	}
	var cnt int64
	db.Model(&model.BookLockSignal{}).Count(&cnt)
	if cnt != 3 {
		t.Errorf("expected 3 rows, got %d", cnt)
	}
}

// TestBookLock_GetByCode verifies the historical read
// path filters by ts_code and since time, oldest first.
func TestBookLock_GetByCode(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	// G22.8: disable the per-tick dedup for this test by
	// setting svc.dedupSeconds = 0. 3 calls 30s apart
	// should all write (the calls are 60s apart in
	// total — outside the 30s dedup window).
	svc.dedupSeconds = 0
	// Insert 3 rows over 2 minutes (no dedup)
	for i := 0; i < 3; i++ {
		_, err := svc.DetectAndWrite(context.Background(), "X.SH",
			decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
			now.Add(time.Duration(i)*30*time.Second))
		if err != nil {
			t.Fatalf("DetectAndWrite[%d]: %v", i, err)
		}
	}
	// since = now - 5min, so all 3 rows returned
	since := now.Add(-5 * time.Minute)
	rows, err := svc.GetByCode(context.Background(), "X.SH", since)
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(rows) != 3 {
		t.Errorf("len = %d, want 3", len(rows))
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].SignalTime.Before(rows[i-1].SignalTime) {
			t.Errorf("rows not oldest-first: [%d]=%v before [%d]=%v",
				i, rows[i].SignalTime, i-1, rows[i-1].SignalTime)
		}
	}
}

// TestBookLock_GetByCodeFiltered verifies GetByCode
// respects the since boundary.
func TestBookLock_GetByCodeFiltered(t *testing.T) {
	db := bookLockTestDB(t)
	now := time.Now()
	svc := newBookLockSvc(t, db)
	// 1 row old (10min ago) and 1 row new (now)
	_, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		now.Add(-10*time.Minute))
	if err != nil {
		t.Fatalf("seed old: %v", err)
	}
	_, err = svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		now)
	if err != nil {
		t.Fatalf("seed new: %v", err)
	}
	// since = now - 5min → only the new row
	rows, err := svc.GetByCode(context.Background(), "X.SH", now.Add(-5*time.Minute))
	if err != nil {
		t.Fatalf("GetByCode: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("len = %d, want 1", len(rows))
	}
}

// TestBookLock_GetByCode_EmptyArgs verifies the input
// validation path on GetByCode.
func TestBookLock_GetByCode_EmptyArgs(t *testing.T) {
	db := bookLockTestDB(t)
	svc := newBookLockSvc(t, db)
	if _, err := svc.GetByCode(context.Background(), "", time.Now()); err == nil {
		t.Error("expected error for empty ts_code")
	}
	if _, err := svc.GetByCode(context.Background(), "X.SH", time.Time{}); err == nil {
		t.Error("expected error for zero since")
	}
}

// TestBookLock_EmptyTsCode verifies the input
// validation path on DetectAndWrite.
func TestBookLock_EmptyTsCode(t *testing.T) {
	db := bookLockTestDB(t)
	svc := newBookLockSvc(t, db)
	_, err := svc.DetectAndWrite(context.Background(), "",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		time.Now())
	if err == nil {
		t.Error("expected error for empty ts_code")
	}
}

// TestBookLock_NilLogger is a sanity check: passing
// nil log should not panic, service uses a nop logger.
func TestBookLock_NilLogger(t *testing.T) {
	db := bookLockTestDB(t)
	svc := NewBookLockSignalService(db, nil, PankouSignalConfig{})
	res, err := svc.DetectAndWrite(context.Background(), "X.SH",
		decimal.NewFromFloat(100.05), decimal.NewFromFloat(100.00),
		time.Now())
	if err != nil {
		t.Fatalf("DetectAndWrite: %v", err)
	}
	if res.Action != "inserted" {
		t.Errorf("Action = %q, want inserted", res.Action)
	}
}
