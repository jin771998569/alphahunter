package akshare

import "testing"

func TestMapStockRow_Industry(t *testing.T) {
	stock, ok := mapStockRow(map[string]any{
		"f12":  "000001",
		"f13":  float64(0),
		"f14":  "平安银行",
		"f100": "BK0001",
		"f101": "银行",
		"f3":   float64(12.34),
	})
	if !ok {
		t.Fatal("expected row to map")
	}
	if !stock.IndustryCode.Valid || stock.IndustryCode.String != "BK0001" {
		t.Fatalf("industry_code=%+v, want BK0001", stock.IndustryCode)
	}
	if !stock.Industry.Valid || stock.Industry.String != "银行" {
		t.Fatalf("industry=%+v, want 银行", stock.Industry)
	}
}
