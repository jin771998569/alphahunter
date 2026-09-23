package baostock

import "testing"

func TestMapIndustryRow(t *testing.T) {
	row := []string{"2026-09-22", "sh.600519", "贵州茅台", "食品饮料", "申万一级行业"}

	got, err := mapIndustryRow(row)
	if err != nil {
		t.Fatal(err)
	}
	if got.TSCode != "600519.SH" {
		t.Fatalf("TSCode=%q, want 600519.SH", got.TSCode)
	}
	if !got.Industry.Valid || got.Industry.String != "食品饮料" {
		t.Fatalf("Industry=%q, want 食品饮料", got.Industry.String)
	}
	if !got.IndustryCode.Valid || got.IndustryCode.String != "SW1:食品饮料" {
		t.Fatalf("IndustryCode=%q, want SW1:食品饮料", got.IndustryCode.String)
	}
}

func TestMapStockRow(t *testing.T) {
	got, err := mapStockRow([]string{"sh.600519", "贵州茅台", "1"})
	if err != nil {
		t.Fatal(err)
	}
	if got.TSCode != "600519.SH" || got.Symbol != "600519" || got.Name != "贵州茅台" {
		t.Fatalf("unexpected stock: %+v", got)
	}
}
