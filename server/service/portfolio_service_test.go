package service

import (
	"context"
	"testing"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

func setupPortfolioTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Portfolio{}); err != nil {
		t.Fatalf("automigrate portfolio: %v", err)
	}
	return db
}

func TestPortfolio_CreateAndList(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	// user 1: 2 portfolios
	_, _ = svc.Create(ctx, 1, CreateRequest{Name: "Paper", InitialCash: decimal.NewFromInt(100000)})
	_, _ = svc.Create(ctx, 1, CreateRequest{Name: "Real", InitialCash: decimal.NewFromInt(50000)})
	// user 2: 1 portfolio
	_, _ = svc.Create(ctx, 2, CreateRequest{Name: "User2", InitialCash: decimal.NewFromInt(200000)})

	rows1, _ := svc.List(ctx, 1)
	if len(rows1) != 2 {
		t.Errorf("user 1 list = %d, want 2", len(rows1))
	}
	if rows1[0].Name != "Paper" {
		t.Errorf("first = %q, want Paper", rows1[0].Name)
	}
	rows2, _ := svc.List(ctx, 2)
	if len(rows2) != 1 {
		t.Errorf("user 2 list = %d, want 1", len(rows2))
	}
}

func TestPortfolio_CreateValidation(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	cases := []CreateRequest{
		{Name: "", InitialCash: decimal.NewFromInt(1000)},
		{Name: "OK", InitialCash: decimal.NewFromInt(-1)},
	}
	for i, c := range cases {
		_, err := svc.Create(ctx, 1, c)
		if !IsBadRequest(err) {
			t.Errorf("case %d: expected ErrBadRequest, got %v", i, err)
		}
	}
}

func TestPortfolio_Get_WrongUser(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	res, _ := svc.Create(ctx, 1, CreateRequest{Name: "Mine", InitialCash: decimal.NewFromInt(10000)})

	// user 2 tries to fetch user 1's portfolio
	if _, err := svc.Get(ctx, 2, res.ID); !IsNotFound(err) {
		t.Errorf("expected ErrNotFound (no leak), got %v", err)
	}
	// user 1 can fetch
	if _, err := svc.Get(ctx, 1, res.ID); err != nil {
		t.Errorf("user 1 should get own portfolio, got %v", err)
	}
}

func TestPortfolio_Update(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	res, _ := svc.Create(ctx, 1, CreateRequest{Name: "Original", InitialCash: decimal.NewFromInt(10000)})

	if err := svc.Update(ctx, 1, res.ID, UpdateRequest{
		Name:        "Renamed",
		InitialCash: decimal.NewFromInt(200000),
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	p, _ := svc.Get(ctx, 1, res.ID)
	if p.Name != "Renamed" {
		t.Errorf("name = %q, want Renamed", p.Name)
	}
	if !p.InitialCash.Equal(decimal.NewFromInt(200000)) {
		t.Errorf("cash = %s, want 200000", p.InitialCash)
	}
}

func TestPortfolio_Update_WrongUser(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	res, _ := svc.Create(ctx, 1, CreateRequest{Name: "Mine", InitialCash: decimal.NewFromInt(10000)})

	if err := svc.Update(ctx, 2, res.ID, UpdateRequest{
		Name:        "Hijack", InitialCash: decimal.NewFromInt(1),
	}); !IsNotFound(err) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestPortfolio_Delete(t *testing.T) {
	db := setupPortfolioTestDB(t)
	// G7.5: Delete cascade 删 position，position 表必须存在
	if err := db.AutoMigrate(&model.Position{}); err != nil {
		t.Fatalf("automigrate position: %v", err)
	}
	svc := NewPortfolioService(db)
	ctx := context.Background()

	res, _ := svc.Create(ctx, 1, CreateRequest{Name: "Test", InitialCash: decimal.NewFromInt(10000)})

	if err := svc.Delete(ctx, 1, res.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := svc.Get(ctx, 1, res.ID); !IsNotFound(err) {
		t.Errorf("after Delete, Get should ErrNotFound, got %v", err)
	}
}

func TestPortfolio_Delete_WrongUser(t *testing.T) {
	db := setupPortfolioTestDB(t)
	svc := NewPortfolioService(db)
	ctx := context.Background()

	res, _ := svc.Create(ctx, 1, CreateRequest{Name: "Mine", InitialCash: decimal.NewFromInt(10000)})

	if err := svc.Delete(ctx, 2, res.ID); !IsNotFound(err) {
		t.Errorf("user 2 should not delete user 1's portfolio, got %v", err)
	}
	// user 1's portfolio still exists
	if _, err := svc.Get(ctx, 1, res.ID); err != nil {
		t.Errorf("user 1 portfolio should still exist, got %v", err)
	}
}

func TestPortfolio_Delete_CascadePositions(t *testing.T) {
	// G7.5 安全修复：删 portfolio 时 cascade 删其下所有 position，
	// 避免"幽灵 position"（portfolio_id 指向不存在的 portfolio）。
	db := setupPortfolioTestDB(t)
	// 多 migrate 1 张表（Position）
	if err := db.AutoMigrate(&model.Position{}); err != nil {
		t.Fatalf("automigrate position: %v", err)
	}
	pfSvc := NewPortfolioService(db)
	posSvc := NewPositionService(db)
	ctx := context.Background()

	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "ToDelete", InitialCash: decimal.NewFromInt(100000)})
	// 加 3 笔 position
	for i, code := range []string{"600519.SH", "000001.SZ", "300750.SZ"} {
		_, err := posSvc.Add(ctx, 1, pf.ID, AddPositionRequest{
			TSCode: code, Shares: 100 * (i + 1), AvgCost: decimal.NewFromInt(1500),
		})
		if err != nil {
			t.Fatalf("Add %s: %v", code, err)
		}
	}
	// 确认有 3 笔
	positions, _ := posSvc.List(ctx, 1, pf.ID)
	if len(positions) != 3 {
		t.Fatalf("setup: positions = %d, want 3", len(positions))
	}

	// 删 portfolio
	if err := pfSvc.Delete(ctx, 1, pf.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	// 验证：portfolio 不在了
	if _, err := pfSvc.Get(ctx, 1, pf.ID); !IsNotFound(err) {
		t.Errorf("portfolio should be gone, got %v", err)
	}
	// 验证：所有 position 也都被 cascade 删了
	for _, code := range []string{"600519.SH", "000001.SZ", "300750.SZ"} {
		var p model.Position
		err := db.Where("ts_code = ?", code).First(&p).Error
		if err == nil {
			t.Errorf("position %s should be cascade-deleted, still exists: %+v", code, p)
		}
	}
}

func TestPortfolio_Delete_NoPositions(t *testing.T) {
	// G7.5 边界 case：删空 portfolio（无 position）也 OK
	db := setupPortfolioTestDB(t)
	if err := db.AutoMigrate(&model.Position{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	pfSvc := NewPortfolioService(db)
	ctx := context.Background()

	pf, _ := pfSvc.Create(ctx, 1, CreateRequest{Name: "Empty", InitialCash: decimal.NewFromInt(1000)})
	if err := pfSvc.Delete(ctx, 1, pf.ID); err != nil {
		t.Errorf("Delete empty portfolio: %v", err)
	}
}
