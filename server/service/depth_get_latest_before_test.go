package service

import (
	"context"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

// newGetLatestBeforeTestDB sets up just the depth table.
func newGetLatestBeforeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:get_latest_before_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := db.AutoMigrate(&model.DepthSnapshot{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func TestDepth_GetLatestBefore_ReturnsPreviousSnapshot(t *testing.T) {
	db := newGetLatestBeforeTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	t1 := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	t2 := time.Date(2026, 7, 22, 10, 0, 10, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t1, "buy", 1, "1.00", "100"),
	})
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t2, "buy", 1, "1.00", "200"),
	})

	got, err := svc.GetLatestBefore(ctx, "X.SH", t2)
	if err != nil {
		t.Fatalf("GetLatestBefore: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("rows = %d, want 1", len(got))
	}
	if !got[0].SnapshotTime.Equal(t1) {
		t.Errorf("snapshot_time = %s, want %s", got[0].SnapshotTime, t1)
	}
}

func TestDepth_GetLatestBefore_ExcludesAtOrAfter(t *testing.T) {
	db := newGetLatestBeforeTestDB(t)
	svc := NewDepthService(db, nil)
	ctx := context.Background()

	t1 := time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC)
	_ = svc.InsertBatch(ctx, []model.DepthSnapshot{
		newDepthRow("X.SH", t1, "buy", 1, "1.00", "100"),
	})

	// t1 == before → should NOT be returned (strictly before).
	_, err := svc.GetLatestBefore(ctx, "X.SH", t1)
	if !IsNotFound(err) {
		t.Errorf("err = %v, want IsNotFound (strictly before excludes equal)", err)
	}
}

func TestDepth_GetLatestBefore_NotFoundWhenEmpty(t *testing.T) {
	db := newGetLatestBeforeTestDB(t)
	svc := NewDepthService(db, nil)
	_, err := svc.GetLatestBefore(context.Background(), "X.SH", time.Now())
	if !IsNotFound(err) {
		t.Errorf("err = %v, want IsNotFound", err)
	}
}

func TestDepth_GetLatestBefore_EmptyInputsReturnBadRequest(t *testing.T) {
	db := newGetLatestBeforeTestDB(t)
	svc := NewDepthService(db, nil)
	if _, err := svc.GetLatestBefore(context.Background(), "", time.Now()); !IsBadRequest(err) {
		t.Errorf("empty tsCode: err = %v, want IsBadRequest", err)
	}
	if _, err := svc.GetLatestBefore(context.Background(), "X.SH", time.Time{}); !IsBadRequest(err) {
		t.Errorf("zero before: err = %v, want IsBadRequest", err)
	}
}
