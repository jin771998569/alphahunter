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
