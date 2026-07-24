package jobs

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
)

// extraSignalsTestDB is a minimal sqlite-in-memory DB
// with the depth_snapshot table. The G18.10 services
// touch this table (and others), but for the
// checkStaleHotData helper we only need depth_snapshot
// + the (ts_code, snapshot_time) index it auto-creates.
//
// We use a per-test tmp file (not :memory: with
// cache=shared) so the DB is fully isolated — multiple
// sub-tests in the same go test run get fresh tables.
// t.TempDir() cleans up at test exit.
func extraSignalsTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	// Sanitize t.Name() for filesystem use — sub-test
	// names contain '/' and special chars.
	safeName := strings.ReplaceAll(strings.ReplaceAll(t.Name(), "/", "_"), " ", "_")
	dir := t.TempDir()
	db, err := gorm.Open(sqlite.Open(dir+"/"+safeName+".db?_busy_timeout=5000"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.DepthSnapshot{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

// G20.3 cleanup: data-too-stale check. Three branches:
//   1. empty table → not stale (cold start, no data yet)
//   2. recent snapshot → not stale
//   3. old snapshot (>60s) → stale with the right age
//   4. exactly at the threshold → not stale (boundary check)
func TestCheckStaleHotData(t *testing.T) {
	cases := []struct {
		name           string
		setupFn        func(t *testing.T, db *gorm.DB)
		wantStale      bool
		wantAgeApprox  time.Duration // compared with abs() tolerance
	}{
		{
			name:      "empty table → not stale",
			setupFn:   func(t *testing.T, db *gorm.DB) {},
			wantStale: false,
		},
		{
			name: "recent snapshot (10s old) → not stale",
			setupFn: func(t *testing.T, db *gorm.DB) {
				if err := db.Create(&model.DepthSnapshot{
					TSCode:       "600519.SH",
					SnapshotTime: time.Now().Add(-10 * time.Second),
					Side:         "buy",
					Level:        1,
					Price:        decimal.NewFromInt(100),
					Volume:       decimal.NewFromInt(100),
				}).Error; err != nil {
					t.Fatalf("seed: %v", err)
				}
			},
			wantStale: false,
		},
		{
			name: "old snapshot (120s) → stale, age ≈ 120s",
			setupFn: func(t *testing.T, db *gorm.DB) {
				if err := db.Create(&model.DepthSnapshot{
					TSCode:       "600519.SH",
					SnapshotTime: time.Now().Add(-120 * time.Second),
					Side:         "buy",
					Level:        1,
					Price:        decimal.NewFromInt(100),
					Volume:       decimal.NewFromInt(100),
				}).Error; err != nil {
					t.Fatalf("seed: %v", err)
				}
			},
			wantStale:     true,
			wantAgeApprox: 120 * time.Second,
		},
		{
			name: "59s old → not stale (just under the 60s threshold)",
			setupFn: func(t *testing.T, db *gorm.DB) {
				if err := db.Create(&model.DepthSnapshot{
					TSCode:       "600519.SH",
					SnapshotTime: time.Now().Add(-(extraSignalsStaleThreshold - time.Second)),
					Side:         "buy",
					Level:        1,
					Price:        decimal.NewFromInt(100),
					Volume:       decimal.NewFromInt(100),
				}).Error; err != nil {
					t.Fatalf("seed: %v", err)
				}
			},
			wantStale: false,
		},
		{
			name: "61s old → stale (just over the threshold)",
			setupFn: func(t *testing.T, db *gorm.DB) {
				if err := db.Create(&model.DepthSnapshot{
					TSCode:       "600519.SH",
					SnapshotTime: time.Now().Add(-(extraSignalsStaleThreshold + time.Second)),
					Side:         "buy",
					Level:        1,
					Price:        decimal.NewFromInt(100),
					Volume:       decimal.NewFromInt(100),
				}).Error; err != nil {
					t.Fatalf("seed: %v", err)
				}
			},
			wantStale:     true,
			wantAgeApprox: 61 * time.Second,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			db := extraSignalsTestDB(t)
			c.setupFn(t, db)
			// Tiny grace period between setup and check so
			// the "10s old" snapshot doesn't accidentally
			// tick over to 11s before we sample age.
			now := time.Now()
			stale, latest, age := checkStaleHotData(context.Background(), db, now)
			if stale != c.wantStale {
				t.Errorf("stale = %v, want %v (age=%s, latest=%s)",
					stale, c.wantStale, age, latest)
			}
			if c.wantStale && c.wantAgeApprox > 0 {
				// Compare with a 5s tolerance for the
				// "120s old" case (test execution time
				// can drift the age a bit).
				diff := age - c.wantAgeApprox
				if diff < 0 {
					diff = -diff
				}
				if diff > 5*time.Second {
					t.Errorf("age = %s, want ~%s (diff %s)",
						age, c.wantAgeApprox, diff)
				}
			}
		})
	}
}
