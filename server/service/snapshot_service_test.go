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

func setupSnapshotTestDB(t *testing.T) (*gorm.DB, *PortfolioService, *PositionService, *SnapshotService) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&model.User{}, &model.Portfolio{}, &model.Position{}, &model.QuoteRealtime{},
		&model.PortfolioSnapshot{},
	); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	// Seed a user (UserService 通常会做；这里直接插一行绕开 bcrypt）。
	if err := db.Create(&model.User{
		Username:     "alice",
		PasswordHash: "x",
	}).Error; err != nil {
		t.Fatalf("seed user: %v", err)
	}
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	snapSvc := NewSnapshotService(db, posSvc)
	return db, pfSvc, posSvc, snapSvc
}

func seedQuote(db *gorm.DB, tsCode string, price string) {
	db.Create(&model.QuoteRealtime{
		TSCode:       tsCode,
		Price:        decimal.NullDecimal{Decimal: decimal.RequireFromString(price), Valid: true},
		SnapshotTime: time.Now(),
	})
}

func TestSnapshot_EmptyPortfolio_AllZeros(t *testing.T) {
	db, pfSvc, _, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})

	view, err := snapSvc.Take(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	if view.PositionCount != 0 {
		t.Errorf("PositionCount = %d, want 0", view.PositionCount)
	}
	if !view.TotalMarketValue.IsZero() {
		t.Errorf("TotalMarketValue = %s, want 0", view.TotalMarketValue)
	}
	if !view.TotalCostBasis.IsZero() {
		t.Errorf("TotalCostBasis = %s, want 0", view.TotalCostBasis)
	}

	// Row 落库确认
	var count int64
	db.Model(&model.PortfolioSnapshot{}).Where("portfolio_id = ?", pf.ID).Count(&count)
	if count != 1 {
		t.Errorf("snapshot rows = %d, want 1", count)
	}
}

func TestSnapshot_OnePosition_TakePersistsTotals(t *testing.T) {
	db, pfSvc, posSvc, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})
	posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	seedQuote(db, "600519.SH", "1600")

	view, err := snapSvc.Take(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("Take: %v", err)
	}
	if view.PositionCount != 1 {
		t.Errorf("PositionCount = %d, want 1", view.PositionCount)
	}
	if want := decimal.NewFromInt(160000); !view.TotalMarketValue.Equal(want) {
		t.Errorf("TotalMarketValue = %s, want %s", view.TotalMarketValue, want)
	}
	if want := decimal.NewFromInt(150000); !view.TotalCostBasis.Equal(want) {
		t.Errorf("TotalCostBasis = %s, want %s", view.TotalCostBasis, want)
	}
	if want := decimal.NewFromInt(10000); !view.TotalUnrealizedPL.Equal(want) {
		t.Errorf("TotalUnrealizedPL = %s, want %s", view.TotalUnrealizedPL, want)
	}
}

func TestSnapshot_TakeIsIdempotentSameDay(t *testing.T) {
	db, pfSvc, posSvc, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})
	posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	seedQuote(db, "600519.SH", "1600")

	// 第一次 Take
	_, _ = snapSvc.Take(ctx, 1, pf.ID)
	// 改 quote + 再 Take（应当覆盖成新数据）
	seedQuote(db, "600519.SH", "1800")
	view, err := snapSvc.Take(ctx, 1, pf.ID)
	if err != nil {
		t.Fatalf("Take 2nd: %v", err)
	}
	if want := decimal.NewFromInt(180000); !view.TotalMarketValue.Equal(want) {
		t.Errorf("TotalMarketValue (2nd) = %s, want %s (overwrite expected)", view.TotalMarketValue, want)
	}

	// Row 数 = 1（覆盖，不是新插一行）
	var count int64
	db.Model(&model.PortfolioSnapshot{}).Where("portfolio_id = ?", pf.ID).Count(&count)
	if count != 1 {
		t.Errorf("snapshot rows = %d, want 1 (upsert not insert)", count)
	}
}

func TestSnapshot_ListChronological(t *testing.T) {
	db, pfSvc, posSvc, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "T", InitialCash: decimal.NewFromInt(100000)})
	posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
		TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500),
	})
	seedQuote(db, "600519.SH", "1600")

	// 直接写 3 行（不同日期）模拟历史
	today := time.Now().UTC()
	for i, p := range []string{"1500", "1600", "1700"} {
		seedQuote(db, "600519.SH", p)
		_ = i
		db.Create(&model.PortfolioSnapshot{
			PortfolioID: pf.ID, SnapshotDate: today.AddDate(0, 0, -2+i),
			PositionCount: 1,
			TotalCostBasis:   decimal.NewFromInt(150000),
			TotalMarketValue: decimal.RequireFromString(p).Mul(decimal.NewFromInt(100)),
			TotalUnrealizedPL: decimal.RequireFromString(p).Mul(decimal.NewFromInt(100)).Sub(decimal.NewFromInt(150000)),
			PLPct: decimal.RequireFromString(p).Mul(decimal.NewFromInt(100)).Sub(decimal.NewFromInt(150000)).Div(decimal.NewFromInt(150000)).Mul(decimal.NewFromInt(100)),
		})
	}

	rows, err := snapSvc.List(ctx, 1, pf.ID, nil, nil)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(rows))
	}
	// 时间 asc：3 天前 market=1500 < 2 天前 market=1600 < 1 天前 market=1700
	// (date 是 string "YYYY-MM-DD"，按字典序也是 asc，验证 market value 单调递增就够了)
	if !rows[0].TotalMarketValue.LessThan(rows[1].TotalMarketValue) {
		t.Errorf("List not asc by time: row0=%s row1=%s", rows[0].TotalMarketValue, rows[1].TotalMarketValue)
	}
	if !rows[1].TotalMarketValue.LessThan(rows[2].TotalMarketValue) {
		t.Errorf("List not asc by time: row1=%s row2=%s", rows[1].TotalMarketValue, rows[2].TotalMarketValue)
	}
}

func TestSnapshot_OwnershipBlocksOtherUser(t *testing.T) {
	db, pfSvc, _, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()
	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "alice-pf", InitialCash: decimal.NewFromInt(100000)})

	// user 2 不该能 Take / List user 1 的 portfolio
	_, err := snapSvc.Take(ctx, 2, pf.ID)
	if err != ErrNotFound {
		t.Errorf("Take(other user) = %v, want ErrNotFound", err)
	}
	_, err = snapSvc.List(ctx, 2, pf.ID, nil, nil)
	if err != ErrNotFound {
		t.Errorf("List(other user) = %v, want ErrNotFound", err)
	}

	// Take 也没真插入行
	var count int64
	db.Model(&model.PortfolioSnapshot{}).Count(&count)
	if count != 0 {
		t.Errorf("snapshot rows = %d, want 0 (other-user attempt must not write)", count)
	}
}

func TestSnapshot_TakeAll_FansOutPerPortfolio(t *testing.T) {
	db, pfSvc, posSvc, snapSvc := setupSnapshotTestDB(t)
	ctx := context.Background()

	// 3 个 portfolio（user 1 名下 2 个 + user 2 名下 1 个）
	// 先 seed 第二个 user
	db.Create(&model.User{Username: "bob", PasswordHash: "x"})
	pf1, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "p1", InitialCash: decimal.NewFromInt(100000)})
	pf2, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "p2", InitialCash: decimal.NewFromInt(50000)})
	pf3, _ := pfSvc.Create(ctx, 2, CreateRequest{Name: "p3", InitialCash: decimal.NewFromInt(80000)})
	_ = pf3
	posSvc.Add(ctx, 1, pf1.ID, AddPositionRequest{TSCode: "600519.SH", Shares: 100, AvgCost: decimal.NewFromInt(1500)})
	seedQuote(db, "600519.SH", "1600")
	posSvc.Add(ctx, 1, pf2.ID, AddPositionRequest{TSCode: "000001.SZ", Shares: 1000, AvgCost: decimal.NewFromInt(10)})
	seedQuote(db, "000001.SZ", "12")

	ok, err := snapSvc.TakeAll(ctx)
	if err != nil {
		t.Fatalf("TakeAll: %v", err)
	}
	if ok != 3 {
		t.Errorf("TakeAll ok = %d, want 3", ok)
	}
	var count int64
	db.Model(&model.PortfolioSnapshot{}).Count(&count)
	if count != 3 {
		t.Errorf("snapshot rows = %d, want 3", count)
	}
}
