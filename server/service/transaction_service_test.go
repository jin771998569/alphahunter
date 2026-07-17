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

func setupTransactionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.Portfolio{}, &model.Position{}, &model.PositionTransaction{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestTransaction_BuyFirstTime(t *testing.T) {
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	res, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero,
	})
	if err != nil {
		t.Fatalf("Record: %v", err)
	}
	if res.NewShares != 100 {
		t.Errorf("NewShares = %d, want 100", res.NewShares)
	}
	// avg_cost = 1500 + 0/100 = 1500
	if !res.NewAvgCost.Equal(decimal.NewFromInt(1500)) {
		t.Errorf("NewAvgCost = %s, want 1500", res.NewAvgCost)
	}
	if !res.RealizedPL.IsZero() {
		t.Errorf("buy shouldn't have realized_pl, got %s", res.RealizedPL)
	}
}

func TestTransaction_BuyDCA(t *testing.T) {
	// Dollar-Cost Averaging：第二笔 buy 算 weighted average cost
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	// Buy 1: 100 @ 1500
	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero,
	})
	// Buy 2: 100 @ 1600 + 100 fee
	// effective price = 1600 + 100/100 = 1601
	// new avg = (100*1500 + 100*1601) / 200 = (150000 + 160100) / 200 = 310100 / 200 = 1550.5
	res, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1600), Fee: decimal.NewFromInt(100),
	})
	if err != nil {
		t.Fatalf("Record buy2: %v", err)
	}
	if res.NewShares != 200 {
		t.Errorf("NewShares = %d, want 200", res.NewShares)
	}
	if !res.NewAvgCost.Equal(decimal.NewFromFloat(1550.5)) {
		t.Errorf("NewAvgCost = %s, want 1550.5", res.NewAvgCost)
	}
}

func TestTransaction_SellWithGain(t *testing.T) {
	// buy 100 @ 1500, sell 50 @ 1700 → realized = (1700-1500) * 50 = 10000
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero,
	})
	res, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "sell", Shares: 50,
		Price: decimal.NewFromInt(1700), Fee: decimal.Zero,
	})
	if err != nil {
		t.Fatalf("Record sell: %v", err)
	}
	// realized = (1700-1500) * 50 - 0 = 10000
	if !res.RealizedPL.Equal(decimal.NewFromInt(10000)) {
		t.Errorf("RealizedPL = %s, want 10000", res.RealizedPL)
	}
	if res.NewShares != 50 {
		t.Errorf("NewShares = %d, want 50", res.NewShares)
	}
	// avg_cost 不变（仍 1500）
	if !res.NewAvgCost.Equal(decimal.NewFromInt(1500)) {
		t.Errorf("avg_cost should not change on sell, got %s, want 1500", res.NewAvgCost)
	}
}

func TestTransaction_SellWithLoss(t *testing.T) {
	// buy 100 @ 1500, sell 50 @ 1400 → realized = (1400-1500) * 50 = -5000
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero,
	})
	res, _ := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "sell", Shares: 50,
		Price: decimal.NewFromInt(1400), Fee: decimal.NewFromInt(50),
	})
	// realized = (1400-1500)*50 - 50 = -5000 - 50 = -5050
	if !res.RealizedPL.Equal(decimal.NewFromInt(-5050)) {
		t.Errorf("RealizedPL = %s, want -5050", res.RealizedPL)
	}
}

func TestTransaction_SellOversell(t *testing.T) {
	// sell 多于持仓 → ErrBadRequest
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero,
	})
	_, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "sell", Shares: 200,
		Price: decimal.NewFromInt(1700), Fee: decimal.Zero,
	})
	if !IsBadRequest(err) {
		t.Errorf("oversell expected ErrBadRequest, got %v", err)
	}
}

func TestTransaction_SellNoPosition(t *testing.T) {
	// 没买过就 sell → ErrBadRequest
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "NONE.SH", Action: "sell", Shares: 10,
		Price: decimal.NewFromInt(100), Fee: decimal.Zero,
	})
	if !IsBadRequest(err) {
		t.Errorf("sell without position expected ErrBadRequest, got %v", err)
	}
}

func TestTransaction_BadAction(t *testing.T) {
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	for _, action := range []string{"", "hold", "HODL", "  ", "B"} {
		_, err := transSvc.Record(ctx, 1, pf.ID, RecordRequest{
			TSCode: "X.SH", Action: action, Shares: 10,
			Price: decimal.NewFromInt(100), Fee: decimal.Zero,
		})
		if !IsBadRequest(err) {
			t.Errorf("action=%q expected ErrBadRequest, got %v", action, err)
		}
	}
}

func TestTransaction_WrongUser(t *testing.T) {
	// user 2 录 user 1 的 portfolio → ErrNotFound
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, err := transSvc.Record(ctx, 2, pf.ID, RecordRequest{
		TSCode: "X.SH", Action: "buy", Shares: 10,
		Price: decimal.NewFromInt(100), Fee: decimal.Zero,
	})
	if !IsNotFound(err) {
		t.Errorf("user 2 record on user 1 portfolio expected ErrNotFound, got %v", err)
	}
}

func TestTransaction_List(t *testing.T) {
	// 测 List（含 realized P&L 倒序 + 跨多笔）
	db := setupTransactionTestDB(t)
	pfSvc := NewPortfolioService(db)
	transSvc := NewTransactionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	day1 := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	day2 := time.Date(2026, 1, 2, 10, 0, 0, 0, time.UTC)
	day3 := time.Date(2026, 1, 3, 10, 0, 0, 0, time.UTC)

	// 3 笔：buy 100 @ 1500, buy 100 @ 1600, sell 50 @ 1700
	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1500), Fee: decimal.Zero, TransDate: day1,
	})
	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "buy", Shares: 100,
		Price: decimal.NewFromInt(1600), Fee: decimal.Zero, TransDate: day2,
	})
	_, _ = transSvc.Record(ctx, 1, pf.ID, RecordRequest{
		TSCode: "600519.SH", Action: "sell", Shares: 50,
		Price: decimal.NewFromInt(1700), Fee: decimal.Zero, TransDate: day3,
	})

	rows, err := transSvc.List(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 3 {
		t.Errorf("list = %d, want 3", len(rows))
	}
	// 按 trans_date desc：sell 在第 0 行
	if rows[0].Action != "sell" {
		t.Errorf("rows[0] action = %s, want sell", rows[0].Action)
	}
	// sell 时刻 avg_cost = 1500 (第一笔 buy 后) — 100 卖时仍是 1500 的 avg
	// 等等：第二笔 buy 后 avg = (100*1500+100*1600)/200 = 1550
	// 然后 sell 50 @ 1700：avg_at_sell 应该是 1550
	if !rows[0].AvgCostAtSell.Equal(decimal.NewFromInt(1550)) {
		t.Errorf("avg_at_sell = %s, want 1550", rows[0].AvgCostAtSell)
	}
	// realized = (1700-1550)*50 = 7500
	if !rows[0].RealizedPL.Equal(decimal.NewFromInt(7500)) {
		t.Errorf("realized_pl = %s, want 7500", rows[0].RealizedPL)
	}
	// buy 行的 realized 应为 0
	if !rows[1].RealizedPL.IsZero() {
		t.Errorf("buy row realized should be 0, got %s", rows[1].RealizedPL)
	}
	if !rows[2].RealizedPL.IsZero() {
		t.Errorf("buy row realized should be 0, got %s", rows[2].RealizedPL)
	}
}
