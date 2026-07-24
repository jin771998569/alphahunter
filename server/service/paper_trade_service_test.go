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

// paperTradeTestDB mirrors autoTradeTestDB but adds
// KlineDaily (for the win-rate / equity-curve joins).
func paperTradeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:paper_trade_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Portfolio{}, &model.Position{},
		&model.PositionTransaction{}, &model.QuoteRealtime{},
		&model.KlineDaily{}, &model.AIPick{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func seedPaperTradeUser(t *testing.T, db *gorm.DB) {
	t.Helper()
	if err := db.Create(&model.User{
		Username: "paper", PasswordHash: "x", IsActive: 1,
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
}

func newPaperTradeSvc(t *testing.T, db *gorm.DB) *PaperTradeService {
	t.Helper()
	portSvc := NewPortfolioService(db)
	return NewPaperTradeService(db, portSvc, zap.NewNop())
}

func TestPaperTrade_Summary_EmptyPortfolio(t *testing.T) {
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	summary, err := svc.Summary(context.Background(), 1)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	// EnsurePaperPortfolio auto-creates with initial_cash=1M.
	if !summary.InitialCash.Equal(decimal.NewFromInt(1_000_000)) {
		t.Errorf("InitialCash = %s, want 1000000", summary.InitialCash.String())
	}
	if summary.PositionCount != 0 {
		t.Errorf("PositionCount = %d, want 0", summary.PositionCount)
	}
	if summary.TransactionCount != 0 {
		t.Errorf("TransactionCount = %d, want 0", summary.TransactionCount)
	}
}

func TestPaperTrade_Summary_WithPositionsAndTrades(t *testing.T) {
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	// Seed 1 paper portfolio + 1 position + 1 quote + 2 transactions.
	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	// 200 shares @ avg_cost 50 = cost 10k.
	if err := db.Create(&model.Position{
		PortfolioID: port.ID,
		TSCode:      "600519.SH",
		Shares:      200,
		AvgCost:     decimal.NewFromInt(50),
	}).Error; err != nil {
		t.Fatalf("seed position: %v", err)
	}
	// Latest quote = 60 → market value 12k → unrealized +2k.
	if err := db.Create(&model.QuoteRealtime{
		TSCode:       "600519.SH",
		SnapshotTime: time.Now(),
		Price:        decimal.NewNullDecimal(decimal.NewFromInt(60)),
	}).Error; err != nil {
		t.Fatalf("seed quote: %v", err)
	}
	now := time.Now()
	// 1 auto + 1 manual transaction
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       200,
		Price:        decimal.NewFromInt(50),
		TransDate:    now,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(99),
	}).Error; err != nil {
		t.Fatalf("seed auto tx: %v", err)
	}
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID,
		TSCode:      "600519.SH",
		Action:      "buy",
		Shares:      100,
		Price:       decimal.NewFromInt(60),
		TransDate:   now.Add(-24 * time.Hour),
		Source:      "manual",
	}).Error; err != nil {
		t.Fatalf("seed manual tx: %v", err)
	}

	summary, err := svc.Summary(context.Background(), 1)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if summary.PositionCount != 1 {
		t.Errorf("PositionCount = %d, want 1", summary.PositionCount)
	}
	// TotalCostBasis = 200 * 50 = 10000 (note: only the 200-share position)
	if !summary.TotalCostBasis.Equal(decimal.NewFromInt(10000)) {
		t.Errorf("TotalCostBasis = %s, want 10000", summary.TotalCostBasis.String())
	}
	// TotalMarketValue = 200 * 60 = 12000
	if !summary.TotalMarketValue.Equal(decimal.NewFromInt(12000)) {
		t.Errorf("TotalMarketValue = %s, want 12000", summary.TotalMarketValue.String())
	}
	// P&L = 12000 - 10000 = 2000
	if !summary.TotalUnrealizedPL.Equal(decimal.NewFromInt(2000)) {
		t.Errorf("TotalUnrealizedPL = %s, want 2000", summary.TotalUnrealizedPL.String())
	}
	if summary.AutoTradeCount != 1 {
		t.Errorf("AutoTradeCount = %d, want 1", summary.AutoTradeCount)
	}
	if summary.ManualTradeCount != 1 {
		t.Errorf("ManualTradeCount = %d, want 1", summary.ManualTradeCount)
	}
}

func TestPaperTrade_WinRate_NoAutoTradesReturnsEmpty(t *testing.T) {
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	report, err := svc.WinRate(context.Background(), 1, 5, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.TotalSignals != 0 {
		t.Errorf("TotalSignals = %d, want 0", report.TotalSignals)
	}
	if !report.WinRate.IsZero() {
		t.Errorf("WinRate = %s, want 0", report.WinRate.String())
	}
}

func TestPaperTrade_WinRate_BuyWins(t *testing.T) {
	// 1 buy at 50, N=1 day later close=60 → buy wins (+20%)
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().Add(-24 * time.Hour)
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(1),
	}).Error; err != nil {
		t.Fatalf("seed tx: %v", err)
	}
	// kline 1 day after transDate at close=60.
	if err := db.Create(&model.KlineDaily{
		TSCode:    "600519.SH",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(60)),
	}).Error; err != nil {
		t.Fatalf("seed kline: %v", err)
	}

	report, err := svc.WinRate(context.Background(), 1, 1, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.TotalSignals != 1 {
		t.Errorf("TotalSignals = %d, want 1", report.TotalSignals)
	}
	if report.Wins != 1 {
		t.Errorf("Wins = %d, want 1", report.Wins)
	}
	if report.Losses != 0 {
		t.Errorf("Losses = %d, want 0", report.Losses)
	}
	if !report.WinRate.Equal(decimal.NewFromInt(1)) {
		t.Errorf("WinRate = %s, want 1", report.WinRate.String())
	}
	// AvgPnLPct = (60-50)/50 * 100 = 20%
	expected := decimal.NewFromInt(20)
	if diff := report.AvgPnLPct.Sub(expected).Abs(); diff.GreaterThan(decimal.NewFromFloat(1e-10)) {
		t.Errorf("AvgPnLPct = %s, want ~20", report.AvgPnLPct.String())
	}
	// by_action.buy.Wins = 1
	bs, ok := report.ByAction["buy"]
	if !ok || bs.Wins != 1 {
		t.Errorf("ByAction[buy] = %+v, want Wins=1", bs)
	}
}

func TestPaperTrade_WinRate_SellWins(t *testing.T) {
	// 1 sell at 50, N=1 day later close=40 → sell wins (+20%)
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().Add(-24 * time.Hour)
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "sell",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(1),
	}).Error; err != nil {
		t.Fatalf("seed tx: %v", err)
	}
	if err := db.Create(&model.KlineDaily{
		TSCode:    "600519.SH",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(40)),
	}).Error; err != nil {
		t.Fatalf("seed kline: %v", err)
	}

	report, err := svc.WinRate(context.Background(), 1, 1, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.Wins != 1 {
		t.Errorf("Wins = %d, want 1 (sell at 50, close 40 → sell signal correct)", report.Wins)
	}
	bs, ok := report.ByAction["sell"]
	if !ok || bs.Wins != 1 {
		t.Errorf("ByAction[sell] = %+v, want Wins=1", bs)
	}
}

func TestPaperTrade_WinRate_BuyLoses(t *testing.T) {
	// 1 buy at 50, N=1 day later close=40 → buy loses (-20%)
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().Add(-24 * time.Hour)
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(1),
	}).Error; err != nil {
		t.Fatalf("seed tx: %v", err)
	}
	if err := db.Create(&model.KlineDaily{
		TSCode:    "600519.SH",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(40)),
	}).Error; err != nil {
		t.Fatalf("seed kline: %v", err)
	}

	report, err := svc.WinRate(context.Background(), 1, 1, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.Wins != 0 || report.Losses != 1 {
		t.Errorf("Wins=%d Losses=%d, want 0/1", report.Wins, report.Losses)
	}
	if !report.WinRate.IsZero() {
		t.Errorf("WinRate = %s, want 0", report.WinRate.String())
	}
}

func TestPaperTrade_WinRate_MixedAcrossActions(t *testing.T) {
	// 2 buy (1 win, 1 loss) + 1 sell (win) = 3 actionable, 2 wins
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	now := time.Now().Add(-48 * time.Hour)

	// Buy #1 (win): entry 50, +1d close 60
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID, TSCode: "A.SH", Action: "buy",
		Shares: 100, Price: decimal.NewFromInt(50),
		TransDate: now, Source: "auto_ai_pick", SourcePickID: pickIDPtr(1),
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Buy #2 (loss): entry 100, +1d close 80
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID, TSCode: "B.SH", Action: "buy",
		Shares: 100, Price: decimal.NewFromInt(100),
		TransDate: now, Source: "auto_ai_pick", SourcePickID: pickIDPtr(2),
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Sell #1 (win): entry 50, +1d close 40
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID, TSCode: "C.SH", Action: "sell",
		Shares: 100, Price: decimal.NewFromInt(50),
		TransDate: now, Source: "auto_ai_pick", SourcePickID: pickIDPtr(3),
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Klines 1d after for each.
	t1 := now.Add(24 * time.Hour)
	for code, close := range map[string]int64{"A.SH": 60, "B.SH": 80, "C.SH": 40} {
		if err := db.Create(&model.KlineDaily{
			TSCode: code, TradeDate: t1,
			Close: decimal.NewNullDecimal(decimal.NewFromInt(close)),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}

	report, err := svc.WinRate(context.Background(), 1, 1, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.TotalSignals != 3 {
		t.Errorf("TotalSignals = %d, want 3", report.TotalSignals)
	}
	if report.Wins != 2 || report.Losses != 1 {
		t.Errorf("Wins=%d Losses=%d, want 2/1", report.Wins, report.Losses)
	}
	// WinRate = 2 / 3 = 0.6667
	expected := decimal.NewFromInt(2).Div(decimal.NewFromInt(3))
	if diff := report.WinRate.Sub(expected).Abs(); diff.GreaterThan(decimal.NewFromFloat(1e-10)) {
		t.Errorf("WinRate = %s, want %s", report.WinRate.String(), expected.String())
	}
}

func TestPaperTrade_WinRate_ClampDays(t *testing.T) {
	// days=0 → defaults to 5; days=999 → clamps to 60.
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	report, err := svc.WinRate(context.Background(), 1, 0, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.Days != 5 {
		t.Errorf("Days = %d, want 5 (default)", report.Days)
	}
	report, err = svc.WinRate(context.Background(), 1, 999, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate: %v", err)
	}
	if report.Days != 60 {
		t.Errorf("Days = %d, want 60 (clamped)", report.Days)
	}
}

func TestPaperTrade_EquityCurve_EmptyHistory(t *testing.T) {
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	points, err := svc.EquityCurve(context.Background(), 1, 30, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve: %v", err)
	}
	if len(points) == 0 {
		t.Error("expected at least 1 equity point (today's date)")
	}
	// With no trades, total value should equal initial cash
	// across the whole window.
	for _, p := range points {
		if !p.TotalValue.Equal(decimal.NewFromInt(1_000_000)) {
			t.Errorf("point %s TotalValue = %s, want 1000000 (no trades)",
				p.Date.Format("2006-01-02"), p.TotalValue.String())
		}
	}
}

func TestPaperTrade_EquityCurve_WithBuyMarksUpByKline(t *testing.T) {
	// Buy 100 shares @ 50 (5k cash out) on day -10.
	// kline on day 0 = 60 → value = 1M - 5k + 100*60 = 1,001,000.
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().AddDate(0, 0, -10)
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID, TSCode: "600519.SH", Action: "buy",
		Shares: 100, Price: decimal.NewFromInt(50),
		TransDate: transDate, Source: "auto_ai_pick", SourcePickID: pickIDPtr(1),
	}).Error; err != nil {
		t.Fatal(err)
	}
	// Close on every day in the window: 50 on day -10 (buy fill),
	// then 60 from day -9 onwards.
	if err := db.Create(&model.KlineDaily{
		TSCode: "600519.SH", TradeDate: dayOnly(transDate),
		Close: decimal.NewNullDecimal(decimal.NewFromInt(50)),
	}).Error; err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= 10; i++ {
		d := dayOnly(transDate.AddDate(0, 0, i))
		if err := db.Create(&model.KlineDaily{
			TSCode: "600519.SH", TradeDate: d,
			Close: decimal.NewNullDecimal(decimal.NewFromInt(60)),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	points, err := svc.EquityCurve(context.Background(), 1, 10, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve: %v", err)
	}
	// The last point should reflect the +1k mark-to-market.
	if len(points) == 0 {
		t.Fatal("expected equity points")
	}
	last := points[len(points)-1]
	expected := decimal.NewFromInt(1_000_000).Sub(decimal.NewFromInt(5000)).Add(decimal.NewFromInt(6000))
	if !last.TotalValue.Equal(expected) {
		t.Errorf("last TotalValue = %s, want %s (initial 1M - 5k cash + 100*60)",
			last.TotalValue.String(), expected.String())
	}
}

func TestPaperTrade_EquityCurve_BenchMarkNormalized(t *testing.T) {
	// Seed 沪深 300 kline: day -10 base 100, day 0 = 110 (+10%).
	// EquityCurve with initial_cash=1M should normalize bench
	// to start at 1M and reach 1.1M on the last day.
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	now := time.Now()
	for i := 10; i >= 0; i-- {
		d := dayOnly(now.AddDate(0, 0, -i))
		// 100 base, +1% per day for 10 days → 110 final.
		price := 100 + int64(10-i)
		if err := db.Create(&model.KlineDaily{
			TSCode: Hs300TSCode, TradeDate: d,
			Close: decimal.NewNullDecimal(decimal.NewFromInt(price)),
		}).Error; err != nil {
			t.Fatal(err)
		}
	}
	points, err := svc.EquityCurve(context.Background(), 1, 10, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve: %v", err)
	}
	// Find the first point with bench set; that should be the
	// earliest equity point in window, which is today-9
	// (EquityCurve walks today, today-1, ..., today-9 for
	// days=10; the bench kline has 11 days of data but
	// the equity curve clips to 10). The bench value is
	// normalized so the *base* close (day-10 = 100 in our
	// seed) maps to initial_cash; subsequent days scale
	// proportionally. So today-9 (close=101) maps to
	// 1.01M, and today-0 (close=110) maps to 1.10M.
	var firstBench, lastBench decimal.Decimal
	for i, p := range points {
		if p.BenchValue.IsPositive() {
			if firstBench.IsZero() {
				firstBench = p.BenchValue
			}
			lastBench = p.BenchValue
			_ = i
		}
	}
	if firstBench.IsZero() {
		t.Fatal("no benchmark points in equity curve")
	}
	// First bench should be ≈ 1.01M (today-9, +1% over base).
	expectedFirst := decimal.NewFromInt(1_010_000)
	if diff := firstBench.Sub(expectedFirst).Abs(); diff.GreaterThan(decimal.NewFromInt(1)) {
		t.Errorf("firstBench = %s, want ~%s (today-9, +1%% over base)", firstBench.String(), expectedFirst.String())
	}
	// Last bench should be ≈ 1.1M (+10% over 10 days).
	expectedLast := decimal.NewFromInt(1_100_000)
	if diff := lastBench.Sub(expectedLast).Abs(); diff.GreaterThan(decimal.NewFromInt(1)) {
		t.Errorf("lastBench = %s, want ~%s", lastBench.String(), expectedLast.String())
	}
}

func TestPaperTrade_EquityCurve_ClampDays(t *testing.T) {
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)
	_, err := svc.EquityCurve(context.Background(), 1, 0, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve: %v", err)
	}
	_, err = svc.EquityCurve(context.Background(), 1, 9999, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve: %v", err)
	}
	// The clamp is silent; the function still returns points.
	// We just want no error and non-empty output.
}

// seedAIPick creates an ai_pick row with the given confidence
// and returns its id. Used by the G20.3 ext confidence-filter
// tests below.
func seedAIPick(t *testing.T, db *gorm.DB, confidence float64) uint64 {
	t.Helper()
	now := time.Now().Add(-24 * time.Hour)
	pick := &model.AIPick{
		TSCode:      "600519.SH",
		PickDate:    now,
		PickTime:    now,
		Action:      "buy",
		Confidence:  decimal.NewFromFloat(confidence),
		RawResponse: `{"test": true}`,
	}
	if err := db.Create(pick).Error; err != nil {
		t.Fatalf("seed ai_pick: %v", err)
	}
	return pick.ID
}

func TestPaperTrade_WinRate_MinConfidenceFiltersLowConfidenceSignals(t *testing.T) {
	// 2 auto-trades: pick #1 confidence=0.5, pick #2 confidence=0.9.
	// min_confidence=0.7 should drop pick #1 from the report.
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	transDate := time.Now().Add(-48 * time.Hour)

	lowConfID := seedAIPick(t, db, 0.5)
	highConfID := seedAIPick(t, db, 0.9)

	// Pick #1: low confidence. Buy at 50, N=1 day later close=40
	// (loss). This should be EXCLUDED from the 0.7-filtered report.
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(lowConfID),
	}).Error; err != nil {
		t.Fatalf("seed low-conf tx: %v", err)
	}
	// Pick #2: high confidence. Buy at 50, N=1 day later close=70
	// (win). This should be INCLUDED.
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "000001.SZ",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    transDate,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(highConfID),
	}).Error; err != nil {
		t.Fatalf("seed high-conf tx: %v", err)
	}
	// Kline for both codes 1 day after transDate.
	if err := db.Create(&model.KlineDaily{
		TSCode:    "600519.SH",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(40)),
	}).Error; err != nil {
		t.Fatalf("seed kline 600519: %v", err)
	}
	if err := db.Create(&model.KlineDaily{
		TSCode:    "000001.SZ",
		TradeDate: transDate.Add(24 * time.Hour),
		Close:     decimal.NewNullDecimal(decimal.NewFromInt(70)),
	}).Error; err != nil {
		t.Fatalf("seed kline 000001: %v", err)
	}

	// No filter: both picks counted. 1 win / 1 loss = 0.5 win rate.
	all, err := svc.WinRate(context.Background(), 1, 1, decimal.Zero)
	if err != nil {
		t.Fatalf("WinRate(0): %v", err)
	}
	if all.TotalSignals != 2 {
		t.Errorf("TotalSignals(no filter) = %d, want 2", all.TotalSignals)
	}
	if all.Wins != 1 || all.Losses != 1 {
		t.Errorf("Wins/Losses(no filter) = %d/%d, want 1/1", all.Wins, all.Losses)
	}

	// Filter at 0.7: only pick #2 counted. 1 win = 1.0 win rate.
	filtered, err := svc.WinRate(context.Background(), 1, 1, decimal.RequireFromString("0.7"))
	if err != nil {
		t.Fatalf("WinRate(0.7): %v", err)
	}
	if filtered.TotalSignals != 1 {
		t.Errorf("TotalSignals(0.7) = %d, want 1", filtered.TotalSignals)
	}
	if filtered.Wins != 1 {
		t.Errorf("Wins(0.7) = %d, want 1", filtered.Wins)
	}
	if filtered.Losses != 0 {
		t.Errorf("Losses(0.7) = %d, want 0", filtered.Losses)
	}
}

func TestPaperTrade_WinRate_MinConfidenceClampedToValidRange(t *testing.T) {
	// Out-of-range min_confidence (negative, > 1) is silently
	// clamped to [0, 1] by the service layer — same behavior
	// as the days clamp. We verify the function still returns
	// a valid report (no panic, no error).
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	if _, err := svc.WinRate(context.Background(), 1, 1, decimal.RequireFromString("-0.5")); err != nil {
		t.Errorf("WinRate(-0.5) error: %v", err)
	}
	if _, err := svc.WinRate(context.Background(), 1, 1, decimal.RequireFromString("1.5")); err != nil {
		t.Errorf("WinRate(1.5) error: %v", err)
	}
}

func TestPaperTrade_EquityCurve_MinConfidenceFiltersAutoTrades(t *testing.T) {
	// 2 auto-trades (one low-conf, one high-conf) + 1 manual trade.
	// min_confidence=0.7 should drop the low-conf auto-trade but
	// keep the manual trade (manual trades don't have source_pick_id
	// and are not subject to the confidence filter).
	//
	// We use kline data with close=60 (vs buy price 50) so the
	// mark-to-market differs depending on how many positions are
	// held. All (3 positions held) → +3000 unrealized. Filtered
	// (2 positions) → +2000 unrealized. Final TotalValue differs
	// by 1000, which is what we assert.
	db := paperTradeTestDB(t)
	seedPaperTradeUser(t, db)
	svc := newPaperTradeSvc(t, db)

	port, _ := NewPortfolioService(db).EnsurePaperPortfolio(context.Background(), 1)
	day1 := time.Now().Add(-72 * time.Hour)
	day2 := time.Now().Add(-48 * time.Hour)
	day3 := time.Now().Add(-24 * time.Hour)

	lowConfID := seedAIPick(t, db, 0.4)
	highConfID := seedAIPick(t, db, 0.8)

	// Low-confidence auto buy at day1 (will be filtered out).
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "600519.SH",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    day1,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(lowConfID),
	}).Error; err != nil {
		t.Fatalf("seed low-conf tx: %v", err)
	}
	// High-confidence auto buy at day2 (will be kept).
	if err := db.Create(&model.PositionTransaction{
		PortfolioID:  port.ID,
		TSCode:       "000001.SZ",
		Action:       "buy",
		Shares:       100,
		Price:        decimal.NewFromInt(50),
		TransDate:    day2,
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(highConfID),
	}).Error; err != nil {
		t.Fatalf("seed high-conf tx: %v", err)
	}
	// Manual buy at day3 (always kept, no source_pick_id).
	if err := db.Create(&model.PositionTransaction{
		PortfolioID: port.ID,
		TSCode:      "000858.SZ",
		Action:      "buy",
		Shares:      100,
		Price:       decimal.NewFromInt(50),
		TransDate:   day3,
		Source:      "manual",
		// SourcePickID: nil (manual)
	}).Error; err != nil {
		t.Fatalf("seed manual tx: %v", err)
	}
	// Kline for all 3 codes at "now" (close=60, +10/share).
	// Use dayOnly to strip time-of-day so the date comparison
	// in closeOnOrBefore works correctly.
	for _, code := range []string{"600519.SH", "000001.SZ", "000858.SZ"} {
		if err := db.Create(&model.KlineDaily{
			TSCode:    code,
			TradeDate: dayOnly(time.Now()),
			Close:     decimal.NewNullDecimal(decimal.NewFromInt(60)),
		}).Error; err != nil {
			t.Fatalf("seed kline %s: %v", code, err)
		}
	}

	// No filter: 3 positions held, all mark up to 60.
	all, err := svc.EquityCurve(context.Background(), 1, 5, decimal.Zero)
	if err != nil {
		t.Fatalf("EquityCurve(0): %v", err)
	}
	if len(all) == 0 {
		t.Fatal("expected non-empty curve")
	}
	allLast := all[len(all)-1].TotalValue

	// Filter at 0.7: 2 positions held (high-conf + manual), low-conf auto dropped.
	filtered, err := svc.EquityCurve(context.Background(), 1, 5, decimal.RequireFromString("0.7"))
	if err != nil {
		t.Fatalf("EquityCurve(0.7): %v", err)
	}
	if len(filtered) == 0 {
		t.Fatal("expected non-empty curve (filtered)")
	}
	filteredLast := filtered[len(filtered)-1].TotalValue

	// The filtered run should have 1 fewer position × 10/share
	// × 100 shares = 1000 less in TotalValue.
	diff := allLast.Sub(filteredLast)
	if !diff.Equal(decimal.NewFromInt(1000)) {
		t.Errorf("TotalValue diff = %s, want 1000 (one position mark-up difference)", diff.String())
	}
}
