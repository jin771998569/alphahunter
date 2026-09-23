package jobs

import (
	"context"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/llm"
)

// aiPickSyncTestDB mirrors the depth-poll test helper: in-memory
// sqlite with the watchlist table migrated. Per-test isolation
// via unique DSN.
func aiPickSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:ai_pick_sync_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Stock{},
		&model.Watchlist{},
		&model.AIPick{},
		&model.ScreenRun{},
		&model.ScreenResult{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newAIPickTestManager builds a manager with a mock provider
// that returns a fixed JSON response.
func newAIPickTestManager(t *testing.T, fixed string) *llm.Manager {
	t.Helper()
	mock := llm.NewMock(llm.MockConfig{
		Name:          "mock",
		FixedResponse: fixed,
	})
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", zap.NewNop())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	return mgr
}

func TestAIPickSync_EmptyHotListSkips(t *testing.T) {
	withEmptyHotCodes(t)

	db := aiPickSyncTestDB(t)
	mgr := newAIPickTestManager(t, `{"action":"buy","confidence":0.5,"reason":"x"}`)
	svc := service.NewAIPickService(db, mgr, zap.NewNop())

	n, err := AIPickSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AIPickSync: %v", err)
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0 (empty watchlist)", n)
	}
}

func TestAIPickSync_NilSvcErrors(t *testing.T) {
	db := aiPickSyncTestDB(t)
	n, err := AIPickSync(nil, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for nil svc")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestAIPickSync_GeneratesForAllWatchlistCodes(t *testing.T) {
	withEmptyHotCodes(t)

	db := aiPickSyncTestDB(t)
	mgr := newAIPickTestManager(t, `{"action":"buy","confidence":0.7,"reason":"强势"}`)
	svc := service.NewAIPickService(db, mgr, zap.NewNop())

	// Seed 3 watchlist rows. (Distinct codes so the hot list
	// has 3 entries.)
	seedWatchlist(t, db, 1, "600519.SH")
	seedWatchlist(t, db, 1, "000001.SZ")
	seedWatchlist(t, db, 2, "601318.SH")

	n, err := AIPickSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AIPickSync: %v", err)
	}
	if n != 3 {
		t.Errorf("records_affected = %d, want 3", n)
	}

	// DB should have 3 rows.
	var rows []model.AIPick
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 3 {
		t.Errorf("db rows = %d, want 3", len(rows))
	}
}

func TestAIPickSync_ContinuesOnSingleCodeFailure(t *testing.T) {
	// Use a chatErr on the mock so every call fails. The job
	// should log warn per code but still return records_affected=0
	// (no successes). The point of this test is "doesn't blow
	// up the whole tick on a per-code error".
	db := aiPickSyncTestDB(t)
	mock := llm.NewMock(llm.MockConfig{
		Name:    "mock",
		ChatErr: context.DeadlineExceeded,
	})
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", zap.NewNop())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	svc := service.NewAIPickService(db, mgr, zap.NewNop())

	seedWatchlist(t, db, 1, "600519.SH")
	seedWatchlist(t, db, 1, "000001.SZ")

	n, err := AIPickSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AIPickSync should not error on per-code failure: %v", err)
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0 (every call failed)", n)
	}
}

func TestAIPickSync_TimeBound(t *testing.T) {
	// Sanity check: the function returns within a reasonable
	// wall-clock window even with a slow mock. (Mock is fast;
	// this is mostly a regression guard against an accidental
	// infinite loop.)
	db := aiPickSyncTestDB(t)
	mgr := newAIPickTestManager(t, `{"action":"hold","confidence":0.5,"reason":"x"}`)
	svc := service.NewAIPickService(db, mgr, zap.NewNop())
	seedWatchlist(t, db, 1, "600519.SH")

	start := time.Now()
	_, err := AIPickSync(svc, db, zap.NewNop())()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("AIPickSync: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("AIPickSync took %s, want < 5s (mock is fast)", elapsed)
	}
}

func TestAIPickSync_UsesCompletedScreenRunAndLinksResults(t *testing.T) {
	db := aiPickSyncTestDB(t)
	mgr := newAIPickTestManager(t, `{"action":"buy","confidence":0.8,"reason":"行业与趋势共振"}`)
	svc := service.NewAIPickService(db, mgr, zap.NewNop())
	date := time.Now().UTC().Truncate(24 * time.Hour)
	run := model.ScreenRun{RunDate: date, Profile: "swing", Status: "done", FilterPassedCount: 2}
	if err := db.Create(&run).Error; err != nil {
		t.Fatalf("seed screen run: %v", err)
	}
	if err := db.Create([]model.ScreenResult{
		{RunID: run.ID, RunDate: date, TSCode: "000001.SZ", IndustryCode: "BK0001", FactorScores: []byte(`{"trend":80}`), CompositeScore: 80, RankInRun: 1, EnteredAI: 1},
		{RunID: run.ID, RunDate: date, TSCode: "600000.SH", IndustryCode: "BK0001", FactorScores: []byte(`{"trend":70}`), CompositeScore: 70, RankInRun: 2, EnteredAI: 1},
	}).Error; err != nil {
		t.Fatalf("seed screen results: %v", err)
	}

	n, err := AIPickSync(svc, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("AIPickSync: %v", err)
	}
	if n != 2 {
		t.Fatalf("records_affected=%d, want 2", n)
	}
	var linked int64
	if err := db.Model(&model.ScreenResult{}).Where("ai_pick_id IS NOT NULL").Count(&linked).Error; err != nil {
		t.Fatalf("count linked results: %v", err)
	}
	if linked != 2 {
		t.Fatalf("linked screen results=%d, want 2", linked)
	}
}
