package service

import (
	"context"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

// newDepthTestDB creates an in-memory sqlite with the
// depth_snapshot table migrated. Per-test isolation via
// unique DSN so parallel tests don't share state.
func newDepthTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:depth_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.DepthSnapshot{}); err != nil {
		t.Fatalf("automigrate depth_snapshot: %v", err)
	}
	return db
}

// newDepthRow is a tiny builder that fills in the only
// required fields (ts_code, snapshot_time, side, level) and
// lets the caller override price / volume via the variadic
// patch. Keeps the test fixtures short.
func newDepthRow(tsCode string, snapshotTime time.Time, side string, level int, price, vol string) model.DepthSnapshot {
	p, _ := decimal.NewFromString(price)
	v, _ := decimal.NewFromString(vol)
	return model.DepthSnapshot{
		TSCode:       tsCode,
		SnapshotTime: snapshotTime,
		Side:         side,
		Level:        level,
		Price:        p,
		Volume:       v,
	}
}

func TestDepth_InsertBatch_Persists(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	now := time.Now().Add(30 * time.Second)
	rows := []model.DepthSnapshot{
		newDepthRow("600519.SH", now, "buy", 1, "1700.50", "100"),
		newDepthRow("600519.SH", now, "buy", 2, "1700.00", "200"),
		newDepthRow("600519.SH", now, "sell", 1, "1701.00", "150"),
	}
	if err := svc.InsertBatch(ctx, rows); err != nil {
		t.Fatalf("InsertBatch: %v", err)
	}
	var count int64
	db.Model(&model.DepthSnapshot{}).Count(&count)
	if count != 3 {
		t.Errorf("rows = %d, want 3", count)
	}
}

func TestDepth_InsertBatch_EmptyIsNoop(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	if err := svc.InsertBatch(context.Background(), nil); err != nil {
		t.Fatalf("InsertBatch(nil): %v", err)
	}
	if err := svc.InsertBatch(context.Background(), []model.DepthSnapshot{}); err != nil {
		t.Fatalf("InsertBatch([]): %v", err)
	}
}

func TestDepth_GetLatest_ReturnsMostRecent(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 7, 22, 9, 59, 0, 0, time.UTC)
	curr := time.Now().Add(30 * time.Second)
	oldRows := []model.DepthSnapshot{
		newDepthRow("600519.SH", old, "buy", 1, "1700.00", "100"),
	}
	currRows := []model.DepthSnapshot{
		newDepthRow("600519.SH", curr, "buy", 1, "1700.50", "200"),
		newDepthRow("600519.SH", curr, "sell", 1, "1701.00", "150"),
	}
	_ = svc.InsertBatch(ctx, oldRows)
	_ = svc.InsertBatch(ctx, currRows)

	got, err := svc.GetLatest(ctx, "600519.SH")
	if err != nil {
		t.Fatalf("GetLatest: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("rows = %d, want 2 (only the curr snapshot)", len(got))
	}
	// Spot-check: first row should be buy 1 at 1700.50
	if got[0].Side != "buy" || got[0].Level != 1 {
		t.Errorf("got[0]: side=%q level=%d, want buy/1", got[0].Side, got[0].Level)
	}
	if !got[0].Price.Equal(decimal.RequireFromString("1700.50")) {
		t.Errorf("got[0]: price = %s, want 1700.50", got[0].Price)
	}
}

func TestDepth_GetLatest_NotFoundReturnsErrNotFound(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.GetLatest(context.Background(), "999999.SH")
	if !IsNotFound(err) {
		t.Errorf("err = %v, want IsNotFound", err)
	}
}

func TestDepth_GetLatest_EmptyTsCodeReturnsBadRequest(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.GetLatest(context.Background(), "")
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestDepth_GetHistory_SinceFilter(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	t1 := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 22, 9, 5, 0, 0, time.UTC)
	t3 := time.Date(2026, 7, 22, 9, 10, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t1, "buy", 1, "1.00", "10"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t2, "buy", 1, "2.00", "20"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t3, "buy", 1, "3.00", "30"),
	})

	// Since t2 → expect 2 rows (t2 and t3)
	got, err := svc.GetHistory(ctx, "X.SH", t2)
	if err != nil {
		t.Fatalf("GetHistory: %v", err)
	}
	if len(got) != 2 {
		t.Errorf("rows = %d, want 2", len(got))
	}
	// Since zero → expect all 3
	all, err := svc.GetHistory(ctx, "X.SH", time.Time{})
	if err != nil {
		t.Fatalf("GetHistory(no since): %v", err)
	}
	if len(all) != 3 {
		t.Errorf("all rows = %d, want 3", len(all))
	}
}

func TestDepth_DeleteOlderThan(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	old := time.Date(2026, 7, 22, 8, 0, 0, 0, time.UTC)
	curr := time.Now().Add(30 * time.Second)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", old, "buy", 1, "1.00", "10"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", curr, "buy", 1, "2.00", "20"),
	})
	cutoff := time.Date(2026, 7, 22, 9, 0, 0, 0, time.UTC)
	deleted, err := svc.DeleteOlderThan(ctx, cutoff)
	if err != nil {
		t.Fatalf("DeleteOlderThan: %v", err)
	}
	if deleted != 1 {
		t.Errorf("deleted = %d, want 1", deleted)
	}
	var count int64
	db.Model(&model.DepthSnapshot{}).Count(&count)
	if count != 1 {
		t.Errorf("remaining = %d, want 1", count)
	}
}

func TestDepth_DeleteOlderThan_ZeroCutoffReturnsBadRequest(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.DeleteOlderThan(context.Background(), time.Time{})
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

// =================================================================
// G18.x.a: DepthService.Aggregate tests
// =================================================================
//
// Pure-function tests for the period-bucketed volume
// aggregate. Same boundary semantics as the G18.11a
// bucketCancelSignals / G18.10/11c bucketExtraSignals
// helpers on the frontend (UTC minute alignment, partial
// current bucket excluded, empty buckets visible between
// first and last populated bucket).
//
// Fixture pattern: seed N snapshots at known timestamps
// (5 levels × 2 sides = 10 rows per snapshot), call
// Aggregate, assert per-bucket bid/ask volume / amount /
// snapshot count.

// depthSnapshotFixture builds a full 5-level buy + 5-level
// sell snapshot at the given time. Caller passes price
// ladder (5 entries, bid1..bid5) and ask ladder (5
// entries, ask1..ask5) and the per-level volume (1
// slice applied to all 5 levels). Keeps test setup short.
func depthSnapshotFixture(tsCode string, ts time.Time, bidPrices, askPrices, vols []decimal.Decimal) []model.DepthSnapshot {
	if len(bidPrices) != 5 || len(askPrices) != 5 {
		panic("depthSnapshotFixture: need 5 bid + 5 ask prices")
	}
	rows := make([]model.DepthSnapshot, 0, 10)
	for i := 0; i < 5; i++ {
		v := decimal.Zero
		if i < len(vols) {
			v = vols[i]
		}
		rows = append(rows, model.DepthSnapshot{
			TSCode: tsCode, SnapshotTime: ts,
			Side: "buy", Level: i + 1,
			Price: bidPrices[i], Volume: v, OrderCount: 1,
		})
		rows = append(rows, model.DepthSnapshot{
			TSCode: tsCode, SnapshotTime: ts,
			Side: "sell", Level: i + 1,
			Price: askPrices[i], Volume: v, OrderCount: 1,
		})
	}
	return rows
}

func TestDepth_Aggregate_BasicBidAskTotals(t *testing.T) {
	// 3 snapshots at t=10:00, 10:05, 10:10. Aggregate
	// with bucket=5m, window=30m. Should return 3
	// populated buckets (one per snapshot_time, each
	// lands in its own 5m bucket — 10:00, 10:05, 10:10).
	// bid = buy volume sum, ask = sell volume sum, amount
	// = price × volume.
	db := newDepthTestDB(t)
	now := time.Now().Add(30 * time.Second).Truncate(5 * time.Minute) // align to 5min boundary, +30s wall offset
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	// Seed at -14m, -9m, -4m (relative to 5min
	// boundary). All land in 3 distinct 5min buckets
	// before the currentBucketStart. With bucket=5m and
	// window=30m → 3 distinct populated buckets.
	for _, snapTs := range []time.Time{now.Add(-14 * time.Minute), now.Add(-9 * time.Minute), now.Add(-4 * time.Minute)} {
		for _, r := range depthSnapshotFixture("X.SH", snapTs, bidPrices, askPrices, vols) {
			if err := db.Create(&r).Error; err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
	}
	svc := NewDepthService(db, nil)
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 30, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if len(buckets) != 3 {
		t.Fatalf("len(buckets) = %d, want 3", len(buckets))
	}
	// Each bucket should have bid_volume=300, ask_volume=300,
	// snapshot_count=1.
	for i, b := range buckets {
		expectedVol := decimal.NewFromInt(300)
		if !b.BidVolumeTotal.Equal(expectedVol) {
			t.Errorf("bucket[%d] BidVolumeTotal = %s, want 300", i, b.BidVolumeTotal)
		}
		if !b.AskVolumeTotal.Equal(expectedVol) {
			t.Errorf("bucket[%d] AskVolumeTotal = %s, want 300", i, b.AskVolumeTotal)
		}
		if b.SnapshotCount != 1 {
			t.Errorf("bucket[%d] SnapshotCount = %d, want 1", i, b.SnapshotCount)
		}
		// OrderCount is per row, 10 rows × 1 = 10 per snapshot.
		if b.BidOrderCount != 5 {
			t.Errorf("bucket[%d] BidOrderCount = %d, want 5", i, b.BidOrderCount)
		}
		if b.AskOrderCount != 5 {
			t.Errorf("bucket[%d] AskOrderCount = %d, want 5", i, b.AskOrderCount)
		}
		// Amount sanity: ask amount > bid amount (ask prices
		// are higher than bid prices, same volumes).
		if !b.AskAmountTotal.GreaterThan(b.BidAmountTotal) {
			t.Errorf("bucket[%d] AskAmount %s not > BidAmount %s", i, b.AskAmountTotal, b.BidAmountTotal)
		}
	}
}

func TestDepth_Aggregate_EmptyBucketsVisible(t *testing.T) {
	// 2 snapshots 5m apart, in different 5min buckets
	// (now-9m, now-4m). 3rd seed (now-14m) lands in
	// another bucket; the middle bucket (now-9m..-4m
	// 5min span) should be empty.
	db := newDepthTestDB(t)
	now := time.Now().Add(30 * time.Second).Truncate(5 * time.Minute)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	// Seed at -14m, -4m. With bucket=5m and now on a
	// 5min boundary, these land in 3 distinct 5min
	// buckets; the middle bucket (between -9m and -4m)
	// is empty.
	for _, snapTs := range []time.Time{now.Add(-14 * time.Minute), now.Add(-4 * time.Minute)} {
		for _, r := range depthSnapshotFixture("X.SH", snapTs, bidPrices, askPrices, vols) {
			if err := db.Create(&r).Error; err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
	}
	svc := NewDepthService(db, nil)
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 30, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if len(buckets) != 3 {
		t.Fatalf("len(buckets) = %d, want 3", len(buckets))
	}
	// Middle bucket should be empty.
	mid := buckets[1]
	if !mid.BidVolumeTotal.IsZero() || !mid.AskVolumeTotal.IsZero() {
		t.Errorf("mid bucket should be empty, got bid=%s ask=%s", mid.BidVolumeTotal, mid.AskVolumeTotal)
	}
	if mid.SnapshotCount != 0 {
		t.Errorf("mid bucket SnapshotCount = %d, want 0", mid.SnapshotCount)
	}
}

func TestDepth_Aggregate_PartialCurrentBucketExcluded(t *testing.T) {
	// now=10:14 → current bucket is 10:10-10:15, partial.
	// A snapshot at 10:12 should be excluded; a snapshot
	// at 10:08 should be included (lands in 10:05-10:10).
	db := newDepthTestDB(t)
	// Anchor now near the end of a 5-minute bucket so the -2m and -6m
	// fixtures always land in different buckets, regardless of wall time.
	now := time.Now().Truncate(5 * time.Minute).Add(4*time.Minute + 30*time.Second)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	for _, snapTs := range []time.Time{now.Add(-2 * time.Minute), now.Add(-6 * time.Minute)} {
		for _, r := range depthSnapshotFixture("X.SH", snapTs, bidPrices, askPrices, vols) {
			if err := db.Create(&r).Error; err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
	}
	svc := NewDepthService(db, nil)
	// Pin "now" for the test by using the 14m offset from
	// the seed times so the partial current bucket
	// semantics are deterministic. The service uses
	// time.Now() internally — we set up the test data so
	// now=10:14 is the natural anchor.
	// Window=10m so we only look back to 10:04.
	// The 10:12 snapshot should be excluded (partial).
	// The 10:08 snapshot should be included.
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 10, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	// The 10:08 snapshot is in the 10:05-10:10 bucket
	// (complete). The 10:12 snapshot is in 10:10-10:15
	// (partial current, excluded).
	// So buckets should be just [10:05-10:10] with 1 snapshot.
	if len(buckets) != 1 {
		t.Fatalf("len(buckets) = %d, want 1 (partial current excluded)", len(buckets))
	}
	if buckets[0].SnapshotCount != 1 {
		t.Errorf("SnapshotCount = %d, want 1", buckets[0].SnapshotCount)
	}
}

func TestDepth_Aggregate_MultipleSnapshotsInOneBucket(t *testing.T) {
	// 3 snapshots within the same 5m bucket. All
	// should aggregate into a single bucket.
	// snapshot_count should be 3, volume should be 3x a
	// single snapshot.
	db := newDepthTestDB(t)
	now := time.Now().Add(30 * time.Second).Truncate(5 * time.Minute)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	// 3 snapshots in the same 5min bucket (now-9m, -8m,
	// -7m → all in [-10m, -5m) bucket, the second-to-
	// last bucket before now). Should aggregate into 1
	// bucket with SnapshotCount=3.
	for _, snapTs := range []time.Time{now.Add(-9 * time.Minute), now.Add(-8 * time.Minute), now.Add(-7 * time.Minute)} {
		for _, r := range depthSnapshotFixture("X.SH", snapTs, bidPrices, askPrices, vols) {
			if err := db.Create(&r).Error; err != nil {
				t.Fatalf("seed: %v", err)
			}
		}
	}
	svc := NewDepthService(db, nil)
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 10, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if len(buckets) != 1 {
		t.Fatalf("len(buckets) = %d, want 1", len(buckets))
	}
	if buckets[0].SnapshotCount != 3 {
		t.Errorf("SnapshotCount = %d, want 3 (3 distinct snapshot_times)", buckets[0].SnapshotCount)
	}
	// 3 snapshots × 300 vol/side = 900 per side.
	expected := decimal.NewFromInt(900)
	if !buckets[0].BidVolumeTotal.Equal(expected) {
		t.Errorf("BidVolumeTotal = %s, want %s", buckets[0].BidVolumeTotal, expected)
	}
}

func TestDepth_Aggregate_NoData(t *testing.T) {
	// Empty table → empty slice (handler maps to 404).
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	now := time.Now().Add(30 * time.Second)
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 60, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if len(buckets) != 0 {
		t.Errorf("len(buckets) = %d, want 0 (empty table)", len(buckets))
	}
}

func TestDepth_Aggregate_EmptyTsCode(t *testing.T) {
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.Aggregate(context.Background(), "", 5, 60)
	if !IsBadRequest(err) {
		t.Errorf("err = %v, want IsBadRequest", err)
	}
}

func TestDepth_Aggregate_ClampsInputs(t *testing.T) {
	// sub-1m bucket → 1m; sub-bucket window → bucket;
	// over-1440m window → 1440m. Sanity check, no error.
	db := newDepthTestDB(t)
	svc := NewDepthService(db, nil)
	cases := []struct {
		name        string
		bucket      int
		window      int
	}{
		{"bucket=0 → 1", 0, 60},
		{"bucket=999 → 60", 999, 60},
		{"window < bucket → bucket", 30, 5},
		{"window > 1440 → 1440", 60, 9999},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := svc.Aggregate(context.Background(), "X.SH", c.bucket, c.window)
			if err != nil {
				t.Errorf("Aggregate(%d, %d) err = %v", c.bucket, c.window, err)
			}
		})
	}
}

func TestDepth_Aggregate_IgnoresUnknownSide(t *testing.T) {
	// Defensive: a row with side="unknown" should be
	// skipped, not corrupt the bid/ask sums.
	db := newDepthTestDB(t)
	now := time.Now().Add(30 * time.Second).Truncate(5 * time.Minute)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	for _, r := range depthSnapshotFixture("X.SH", now.Add(-7*time.Minute), bidPrices, askPrices, vols) {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	// Add a bogus row with side="unknown" — should be
	// dropped silently, not corrupt the totals.
	if err := db.Create(&model.DepthSnapshot{
		TSCode: "X.SH", SnapshotTime: now.Add(-7 * time.Minute),
		Side: "unknown", Level: 1,
		Price: decimal.NewFromFloat(99.95), Volume: decimal.NewFromInt(999),
		OrderCount: 999,
	}).Error; err != nil {
		t.Fatalf("seed bogus: %v", err)
	}
	svc := NewDepthService(db, nil)
	buckets, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 10, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
	if len(buckets) != 1 {
		t.Fatalf("len(buckets) = %d, want 1", len(buckets))
	}
	// 999-volume bogus row should not appear in either side.
	if !buckets[0].BidVolumeTotal.Equal(decimal.NewFromInt(300)) {
		t.Errorf("BidVolumeTotal = %s, want 300 (bogus row ignored)", buckets[0].BidVolumeTotal)
	}
	if !buckets[0].AskVolumeTotal.Equal(decimal.NewFromInt(300)) {
		t.Errorf("AskVolumeTotal = %s, want 300 (bogus row ignored)", buckets[0].AskVolumeTotal)
	}
}

func TestDepth_Aggregate_NilLogger(t *testing.T) {
	// Sanity: passing nil log shouldn't panic. Service
	// uses nop logger.
	db := newDepthTestDB(t)
	now := time.Now().Add(30 * time.Second)
	bidPrices := []decimal.Decimal{
		decimal.NewFromFloat(99.95), decimal.NewFromFloat(99.90),
		decimal.NewFromFloat(99.85), decimal.NewFromFloat(99.80),
		decimal.NewFromFloat(99.75),
	}
	askPrices := []decimal.Decimal{
		decimal.NewFromFloat(100.00), decimal.NewFromFloat(100.05),
		decimal.NewFromFloat(100.10), decimal.NewFromFloat(100.15),
		decimal.NewFromFloat(100.20),
	}
	vols := []decimal.Decimal{decimal.NewFromInt(100), decimal.NewFromInt(80), decimal.NewFromInt(60), decimal.NewFromInt(40), decimal.NewFromInt(20)}
	for _, r := range depthSnapshotFixture("X.SH", now.Add(-2*time.Minute), bidPrices, askPrices, vols) {
		if err := db.Create(&r).Error; err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	svc := NewDepthService(db, nil)
	_, err := svc.aggregateWithNow(context.Background(), "X.SH", 5, 10, now)
	if err != nil {
		t.Fatalf("Aggregate: %v", err)
	}
}
