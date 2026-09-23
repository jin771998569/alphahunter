package jobs

import (
	"context"
	"database/sql"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
)

func TestBackfillStockIndustry_UpdatesValidRowsAndPreservesMissing(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:stock_industry_backfill?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.Stock{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	if err := db.Create([]model.Stock{
		{TSCode: "000001.SZ", Symbol: "000001", Name: "平安银行", Market: "SZ", IsActive: 1},
		{TSCode: "600000.SH", Symbol: "600000", Name: "浦发银行", Market: "SH", IsActive: 1,
			Industry: sql.NullString{String: "银行", Valid: true}, IndustryCode: sql.NullString{String: "BK0001", Valid: true}},
	}).Error; err != nil {
		t.Fatalf("seed: %v", err)
	}

	updated, warnings, err := BackfillStockIndustry(context.Background(), db, []model.Stock{
		{TSCode: "000001.SZ", Industry: sql.NullString{String: "证券", Valid: true}, IndustryCode: sql.NullString{String: "BK0002", Valid: true}},
		{TSCode: "600000.SH"},
	})
	if err != nil {
		t.Fatalf("backfill: %v", err)
	}
	if updated != 1 || warnings != 1 {
		t.Fatalf("updated=%d warnings=%d, want 1/1", updated, warnings)
	}
	var stock model.Stock
	if err := db.First(&stock, "ts_code = ?", "600000.SH").Error; err != nil {
		t.Fatalf("load preserved row: %v", err)
	}
	if stock.IndustryCode.String != "BK0001" || stock.Industry.String != "银行" {
		t.Fatalf("existing industry overwritten: %+v", stock)
	}
}
