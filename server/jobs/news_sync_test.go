package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/source/news"
)

// newsSyncTestDB mirrors the ai_pick_sync test helper: in-memory
// sqlite with the news + watchlist + stock tables migrated.
// Per-test isolation via unique DSN that includes the test name.
func newsSyncTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:news_sync_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Stock{},
		&model.Watchlist{},
		&model.News{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newNewsTestProvider builds a mock news provider with fixed items.
// The provider Name is used as the `source` column on persisted rows
// (see service.FromProviderItem), so test assertions can identify
// the origin.
func newNewsTestProvider(name string, items []news.News) news.Provider {
	return news.NewMock(news.MockConfig{
		Name:       name,
		FixedItems: items,
	})
}

func TestNewsSync_NilSvcErrors(t *testing.T) {
	db := newsSyncTestDB(t)
	prov := newNewsTestProvider("mock", nil)
	agg := service.NewAggregator([]news.Provider{prov}, zap.NewNop())

	n, err := NewsSync(nil, agg, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for nil svc")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestNewsSync_NilAggregatorErrors(t *testing.T) {
	db := newsSyncTestDB(t)
	svc := service.NewNewsService(db, zap.NewNop())

	n, err := NewsSync(svc, nil, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for nil aggregator")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestNewsSync_EmptyWatchlistSkips(t *testing.T) {
	// G22.10.b: nil dev hot codes so the "empty watchlist"
	// assertion actually sees an empty hot set.
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	db := newsSyncTestDB(t)
	svc := service.NewNewsService(db, zap.NewNop())
	prov := newNewsTestProvider("mock", []news.News{
		{Title: "A", PubTime: time.Now(), Source: "mock"},
	})
	agg := service.NewAggregator([]news.Provider{prov}, zap.NewNop())

	n, err := NewsSync(svc, agg, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("NewsSync: %v", err)
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0 (empty watchlist)", n)
	}
}

func TestNewsSync_AggregatorZeroProvidersErrors(t *testing.T) {
	// Aggregator with no providers is technically legal
	// (NewAggregator tolerates empty slice), but NewsSync's
	// pipeline can't proceed if there are no fetchers. This
	// is a defensive check — if we ever silently no-op on
	// "0 providers", an operator typo in config.yaml would
	// go unnoticed.
	db := newsSyncTestDB(t)
	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewNewsService(db, zap.NewNop())
	agg := service.NewAggregator(nil, zap.NewNop())

	n, err := NewsSync(svc, agg, db, zap.NewNop())()
	if err == nil {
		t.Fatal("expected error for 0 providers")
	}
	if n != 0 {
		t.Errorf("records_affected = %d, want 0", n)
	}
}

func TestNewsSync_PersistsForAllWatchlistCodes(t *testing.T) {
	// G22.10.b: nil dev hot codes so the 3-record watchlist
	// count is the only thing being verified.
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	db := newsSyncTestDB(t)
	// 3 watchlist codes, 2 articles each from one provider
	now := time.Now()
	provItems := map[string][]news.News{
		"600519.SH": {
			{Title: "贵州茅台 业绩增长 创新高", PubTime: now, Source: "mock", Summary: "公司发布年报"},
			{Title: "贵州茅台 股东大会 决议公告", PubTime: now.Add(-1 * time.Hour), Source: "mock"},
		},
		"000001.SZ": {
			{Title: "平安银行 净利润 同比 上涨", PubTime: now, Source: "mock", Summary: "年报披露"},
		},
		"601318.SH": {
			{Title: "中国平安 跌破 新低 风险", PubTime: now, Source: "mock", Summary: "市场承压"},
		},
	}
	// Mock provider returns the same items for any code (it
	// doesn't filter by tsCode), so we union the items.
	all := make([]news.News, 0, 6)
	seen := make(map[string]struct{})
	for _, items := range provItems {
		for _, it := range items {
			if _, ok := seen[it.Title]; ok {
				continue
			}
			seen[it.Title] = struct{}{}
			all = append(all, it)
		}
	}
	prov := newNewsTestProvider("mock", all)
	agg := service.NewAggregator([]news.Provider{prov}, zap.NewNop())

	seedWatchlist(t, db, 1, "600519.SH")
	seedWatchlist(t, db, 1, "000001.SZ")
	seedWatchlist(t, db, 2, "601318.SH")
	svc := service.NewNewsService(db, zap.NewNop())

	n, err := NewsSync(svc, agg, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("NewsSync: %v", err)
	}
	// 3 codes × 1 provider × 4 unique titles = 12 (but mock
	// returns all 4 to each call, so it's 3 * 4 = 12 rows).
	if n != 12 {
		t.Errorf("records_affected = %d, want 12", n)
	}

	// Each title is persisted once per code (UNIQUE on
	// (ts_code, source, title) is per code, not global).
	var rows []model.News
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 12 {
		t.Errorf("db rows = %d, want 12", len(rows))
	}

	// Spot-check sentiment scoring — the positive / negative /
	// neutral headlines should map to the right values.
	// Pick one row per sentiment bucket.
	bySentiment := map[string]model.News{}
	for _, r := range rows {
		bySentiment[r.Sentiment] = r
	}
	if _, ok := bySentiment["positive"]; !ok {
		t.Error("expected at least one positive-sentiment row")
	}
	if _, ok := bySentiment["negative"]; !ok {
		t.Error("expected at least one negative-sentiment row")
	}
}

func TestNewsSync_ContinuesOnSingleCodeProviderFailure(t *testing.T) {
	// G22.10.b: nil dev hot codes so the 1 watchlist code
	// is the only thing NewsSync fetches (5 config codes
	// would otherwise turn this into a 6-record case).
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	// Build a provider that always errors, plus a working
	// one. NewsSync should log+continue on the bad provider
	// and still persist what the good one returns.
	db := newsSyncTestDB(t)
	now := time.Now()
	bad := &errProvider{name: "bad", err: errors.New("upstream down")}
	good := newNewsTestProvider("good", []news.News{
		{Title: "test article", PubTime: now, Source: "good"},
	})
	agg := service.NewAggregator([]news.Provider{bad, good}, zap.NewNop())

	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewNewsService(db, zap.NewNop())

	n, err := NewsSync(svc, agg, db, zap.NewNop())()
	if err != nil {
		t.Fatalf("NewsSync should not error on per-provider failure: %v", err)
	}
	// 1 code × 2 providers: bad fails (0 rows), good writes 1
	if n != 1 {
		t.Errorf("records_affected = %d, want 1", n)
	}
}

func TestNewsSync_ReRunIsIdempotent(t *testing.T) {
	// G22.10.b: nil dev hot codes so the 1 watchlist code
	// is the only thing being deduped (5 config codes would
	// otherwise turn this into a 6-row "idempotent" test).
	saved := global.AH_CONFIG.Depth.HotCodes
	t.Cleanup(func() { global.AH_CONFIG.Depth.HotCodes = saved })
	global.AH_CONFIG.Depth.HotCodes = nil

	// Running the job twice with the same provider data should
	// not produce duplicates — the unique index dedups.
	db := newsSyncTestDB(t)
	now := time.Now()
	prov := newNewsTestProvider("mock", []news.News{
		{Title: "stable headline", PubTime: now, Source: "mock"},
	})
	agg := service.NewAggregator([]news.Provider{prov}, zap.NewNop())

	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewNewsService(db, zap.NewNop())

	if _, err := NewsSync(svc, agg, db, zap.NewNop())(); err != nil {
		t.Fatalf("first run: %v", err)
	}
	if _, err := NewsSync(svc, agg, db, zap.NewNop())(); err != nil {
		t.Fatalf("second run: %v", err)
	}
	var rows []model.News
	if err := db.Find(&rows).Error; err != nil {
		t.Fatalf("query: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("db rows = %d, want 1 (idempotent)", len(rows))
	}
}

func TestNewsSync_TimeBound(t *testing.T) {
	// Sanity check: NewsSync returns within a reasonable
	// wall-clock window for a small watchlist on a fast
	// mock. Regression guard against an accidental infinite
	// loop in the code/provider loop.
	db := newsSyncTestDB(t)
	prov := newNewsTestProvider("mock", []news.News{
		{Title: "fast", PubTime: time.Now(), Source: "mock"},
	})
	agg := service.NewAggregator([]news.Provider{prov}, zap.NewNop())

	seedWatchlist(t, db, 1, "600519.SH")
	svc := service.NewNewsService(db, zap.NewNop())

	start := time.Now()
	_, err := NewsSync(svc, agg, db, zap.NewNop())()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("NewsSync: %v", err)
	}
	if elapsed > 5*time.Second {
		t.Errorf("NewsSync took %s, want < 5s (mock is fast)", elapsed)
	}
}

// errProvider is a news.Provider that always errors on Fetch.
// It exercises the "log+continue on per-provider failure" branch.
type errProvider struct {
	name string
	err  error
}

var _ news.Provider = (*errProvider)(nil)

func (e *errProvider) Name() string { return e.name }
func (e *errProvider) HealthCheck(ctx context.Context) error { return nil }
func (e *errProvider) Fetch(ctx context.Context, tsCode string, since time.Time, limit int) ([]news.News, error) {
	return nil, e.err
}
