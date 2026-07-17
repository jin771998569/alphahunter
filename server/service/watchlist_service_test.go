package service

import (
	"context"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

func setupWatchlistTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Watchlist{}); err != nil {
		t.Fatalf("automigrate watchlist: %v", err)
	}
	return db
}

func TestWatchlist_AddAndList(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	// user 1: add 3 items
	for i, code := range []string{"600519.SH", "000001.SZ", "300750.SZ"} {
		_, err := svc.Add(ctx, 1, AddRequest{TSCode: code, GroupName: "watch", SortOrder: i})
		if err != nil {
			t.Fatalf("Add %s: %v", code, err)
		}
	}
	// user 2: add 1 item (different user, isolated)
	_, err := svc.Add(ctx, 2, AddRequest{TSCode: "999999.SH", GroupName: "watch"})
	if err != nil {
		t.Fatalf("Add user 2: %v", err)
	}

	rows1, err := svc.List(ctx, 1)
	if err != nil {
		t.Fatalf("List user 1: %v", err)
	}
	if len(rows1) != 3 {
		t.Errorf("user 1 list = %d rows, want 3", len(rows1))
	}
	// sort order check
	if rows1[0].TSCode != "600519.SH" || rows1[0].SortOrder != 0 {
		t.Errorf("first row = %+v, want ts_code=600519.SH sort_order=0", rows1[0])
	}

	rows2, _ := svc.List(ctx, 2)
	if len(rows2) != 1 {
		t.Errorf("user 2 list = %d rows, want 1", len(rows2))
	}
}

func TestWatchlist_AddDuplicate(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	_, err := svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})
	if err != nil {
		t.Fatalf("first Add: %v", err)
	}
	_, err = svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})
	if !IsConflict(err) {
		t.Errorf("second Add expected ErrConflict, got %v", err)
	}
}

func TestWatchlist_AddNormalizesCode(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	// Lowercase + space should be normalized to uppercase
	_, err := svc.Add(ctx, 1, AddRequest{TSCode: "  600519.sh  "})
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	rows, _ := svc.List(ctx, 1)
	if len(rows) != 1 || rows[0].TSCode != "600519.SH" {
		t.Errorf("expected normalized 600519.SH, got %+v", rows)
	}
}

func TestWatchlist_Remove(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	res, _ := svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})

	if err := svc.Remove(ctx, 1, res.ID); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	rows, _ := svc.List(ctx, 1)
	if len(rows) != 0 {
		t.Errorf("after Remove, list = %d rows, want 0", len(rows))
	}
}

func TestWatchlist_RemoveNotFound(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	// nonexistent id
	if err := svc.Remove(ctx, 1, 99999); !IsNotFound(err) {
		t.Errorf("expected ErrNotFound, got %v", err)
	}
}

func TestWatchlist_RemoveWrongUser(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	res, _ := svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})

	// user 2 tries to remove user 1's item
	if err := svc.Remove(ctx, 2, res.ID); !IsNotFound(err) {
		t.Errorf("expected ErrNotFound (no leak), got %v", err)
	}
	// user 1's item still exists
	rows, _ := svc.List(ctx, 1)
	if len(rows) != 1 {
		t.Errorf("user 1 should still have 1 row, got %d", len(rows))
	}
}

func TestWatchlist_UpdateNote(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	res, _ := svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})

	note := "trading notes here"
	if err := svc.UpdateNote(ctx, 1, res.ID, &note); err != nil {
		t.Fatalf("UpdateNote: %v", err)
	}
	rows, _ := svc.List(ctx, 1)
	if rows[0].Note == nil || *rows[0].Note != note {
		t.Errorf("note not persisted, got %+v", rows[0].Note)
	}

	// clear note (nil)
	if err := svc.UpdateNote(ctx, 1, res.ID, nil); err != nil {
		t.Fatalf("UpdateNote (clear): %v", err)
	}
	rows, _ = svc.List(ctx, 1)
	if rows[0].Note != nil {
		t.Errorf("note not cleared, got %+v", *rows[0].Note)
	}
}

func TestWatchlist_AddMany(t *testing.T) {
	db := setupWatchlistTestDB(t)
	svc := NewWatchlistService(db)
	ctx := context.Background()

	// First add 2 items
	_, _ = svc.Add(ctx, 1, AddRequest{TSCode: "600519.SH"})
	_, _ = svc.Add(ctx, 1, AddRequest{TSCode: "000001.SZ"})

	// Bulk add: 1 new + 2 duplicates
	added, err := svc.AddMany(ctx, 1, []AddRequest{
		{TSCode: "300750.SZ"},     // new
		{TSCode: "600519.SH"},     // duplicate
		{TSCode: "000001.SZ"},     // duplicate
	})
	if err != nil {
		t.Fatalf("AddMany: %v", err)
	}
	if added != 1 {
		t.Errorf("added = %d, want 1", added)
	}
	rows, _ := svc.List(ctx, 1)
	if len(rows) != 3 {
		t.Errorf("final list = %d, want 3", len(rows))
	}
}
