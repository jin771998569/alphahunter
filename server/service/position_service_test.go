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

func setupPositionTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Portfolio{}, &model.Position{}, &model.QuoteRealtime{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestPosition_AddAndList(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()

	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "Test", InitialCash: decimal.NewFromInt(100000)})

	_, err := posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode:  "600519.SH",
		Shares:  100,
		AvgCost: decimal.NewFromInt(1500),
	})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}

	rows, err := posSvc.List(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 1 {
		t.Errorf("list = %d, want 1", len(rows))
	}
	if rows[0].TSCode != "600519.SH" || rows[0].Shares != 100 {
		t.Errorf("row = %+v", rows[0])
	}
}

func TestPosition_AddUpsert(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	// 第一次 add
	_, _ = posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	// 第二次 add 同 code → 覆盖（不是新增）
	_, err := posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 200, AvgCost: decimal.NewFromInt(1600),
	})
	if err != nil {
		t.Fatalf("Add (upsert): %v", err)
	}

	rows, _ := posSvc.List(ctx, 1, pf.ID)
	if len(rows) != 1 {
		t.Errorf("after upsert, list = %d, want 1", len(rows))
	}
	if rows[0].Shares != 200 || !rows[0].AvgCost.Equal(decimal.NewFromInt(1600)) {
		t.Errorf("upserted = %+v, want shares=200 cost=1600", rows[0])
	}
}

func TestPosition_AddValidation(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	cases := []AddPositionRequest{
		{TSCode: "", Shares: 100, AvgCost: decimal.NewFromInt(100)},
		{TSCode: "x", Shares: -1, AvgCost: decimal.NewFromInt(100)},
		{TSCode: "x", Shares: 100, AvgCost: decimal.NewFromInt(-1)},
	}
	for i, c := range cases {
		if _, err := posSvc.Add(ctx, 1, pf.ID, c); !IsBadRequest(err) {
			t.Errorf("case %d: expected ErrBadRequest, got %v", i, err)
		}
	}
}

func TestPosition_PnLCalculation(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	// 加仓：100 股 @ 1500
	_, _ = posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	// 注入 quote：current price = 1650
	now := time.Now()
	if err := db.Create(&model.QuoteRealtime{
		TSCode: "600519.SH", SnapshotTime: now,
		Price: decimal.NewNullDecimal(decimal.NewFromInt(1650)),
	}).Error; err != nil {
		t.Fatalf("seed quote: %v", err)
	}

	rows, _ := posSvc.List(ctx, 1, pf.ID)
	v := rows[0]
	if !v.CurrentPrice.Equal(decimal.NewFromInt(1650)) {
		t.Errorf("current_price = %s, want 1650", v.CurrentPrice)
	}
	if !v.CostBasis.Equal(decimal.NewFromInt(150000)) {
		t.Errorf("cost_basis = %s, want 150000", v.CostBasis) // 100 * 1500
	}
	if !v.MarketValue.Equal(decimal.NewFromInt(165000)) {
		t.Errorf("market_value = %s, want 165000", v.MarketValue) // 100 * 1650
	}
	if !v.UnrealizedPL.Equal(decimal.NewFromInt(15000)) {
		t.Errorf("unrealized_pl = %s, want 15000", v.UnrealizedPL) // 165000 - 150000
	}
	// pl_pct = 15000 / 150000 * 100 = 10.0
	if !v.PLPct.Equal(decimal.NewFromInt(10)) {
		t.Errorf("pl_pct = %s, want 10", v.PLPct)
	}
}

func TestPosition_NoQuote_ReturnsZeroPrice(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	_, _ = posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "NOQUOTE.SH", Shares: 50, AvgCost: decimal.NewFromInt(10),
	})

	rows, _ := posSvc.List(ctx, 1, pf.ID)
	if !rows[0].CurrentPrice.IsZero() {
		t.Errorf("current_price without quote = %s, want 0", rows[0].CurrentPrice)
	}
	// 没报价时 market_value = 0, unrealized_pl = 0 - cost_basis = -cost_basis
	// （前端在 UI 提示"暂无报价"以避免误读为"亏了"）
	if !rows[0].MarketValue.IsZero() {
		t.Errorf("market_value without quote = %s, want 0", rows[0].MarketValue)
	}
}

func TestPosition_WrongPortfolio(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()

	pf1, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "P1", InitialCash: decimal.NewFromInt(100000)})
	pf2, _ := pfSvc.Create(ctx, 2, CreateRequest{Name: "P2", InitialCash: decimal.NewFromInt(100000)})

	// user 1 加仓
	_, _ = posSvc.Add(ctx, 1, pf1.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})

	// user 2 试 user 1 的 portfolio → ErrNotFound
	if _, err := posSvc.List(ctx, 2, pf1.ID); !IsNotFound(err) {
		t.Errorf("user 2 list user 1 portfolio expected ErrNotFound, got %v", err)
	}
	if _, err := posSvc.Add(ctx, 2, pf1.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 1, AvgCost: decimal.NewFromInt(1),
	}); !IsNotFound(err) {
		t.Errorf("user 2 add to user 1 portfolio expected ErrNotFound, got %v", err)
	}

	// user 2 加自己的 portfolio ok
	if _, err := posSvc.Add(ctx, 2, pf2.ID, AddPositionRequest{
		TSCode: "000001.SZ", Shares: 50, AvgCost: decimal.NewFromInt(10),
	}); err != nil {
		t.Errorf("user 2 add own portfolio: %v", err)
	}
}

func TestPosition_Summary(t *testing.T) {
	db := setupPositionTestDB(t)
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	// 2 个持仓
	_, _ = posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	_, _ = posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "000001.SZ", Shares: 200, AvgCost: decimal.NewFromInt(15),
	})
	// 注入 quote
	now := time.Now()
	db.Create(&model.QuoteRealtime{TSCode: "600519.SH", SnapshotTime: now, Price: decimal.NewNullDecimal(decimal.NewFromInt(1600))})
	db.Create(&model.QuoteRealtime{TSCode: "000001.SZ", SnapshotTime: now, Price: decimal.NewNullDecimal(decimal.NewFromInt(18))})

	sum, err := posSvc.Summary(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if sum.PositionCount != 2 {
		t.Errorf("position_count = %d, want 2", sum.PositionCount)
	}
	// total_cost_basis = 100*1500 + 200*15 = 153000
	if !sum.TotalCostBasis.Equal(decimal.NewFromInt(153000)) {
		t.Errorf("total_cost_basis = %s, want 153000", sum.TotalCostBasis)
	}
	// total_market_value = 100*1600 + 200*18 = 163600
	if !sum.TotalMarketVal.Equal(decimal.NewFromInt(163600)) {
		t.Errorf("total_market_value = %s, want 163600", sum.TotalMarketVal)
	}
	// total_unrealized_pl = 163600 - 153000 = 10600
	if !sum.TotalUnrealPL.Equal(decimal.NewFromInt(10600)) {
		t.Errorf("total_unrealized_pl = %s, want 10600", sum.TotalUnrealPL)
	}
}
