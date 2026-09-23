package service

import (
	"testing"
	"time"
)

func TestScreen_ApplyStockFilterReturnsReasonCodes(t *testing.T) {
	listed := time.Now().AddDate(0, 0, -400)
	cfg := DefaultSelectionFilterConfig()
	cases := []struct {
		name   string
		input  StockScreenInput
		wantOK bool
		want   string
	}{
		{"st", StockScreenInput{Name: "*ST测试", ListedAt: listed, AvgAmount20D: 1e8, TurnoverRate: 5}, false, "st"},
		{"new_listing", StockScreenInput{Name: "正常", ListedAt: time.Now().AddDate(0, 0, -10), AvgAmount20D: 1e8, TurnoverRate: 5}, false, "new_listing"},
		{"low_amount", StockScreenInput{Name: "正常", ListedAt: listed, AvgAmount20D: 1e5, TurnoverRate: 5}, false, "low_amount_20d"},
		{"bad_turnover", StockScreenInput{Name: "正常", ListedAt: listed, AvgAmount20D: 1e8, TurnoverRate: 0}, false, "turnover_out_of_range"},
		{"red_flag", StockScreenInput{Name: "正常", ListedAt: listed, AvgAmount20D: 1e8, TurnoverRate: 5, FinancialRedFlag: true}, false, "financial_red_flag"},
		{"pass", StockScreenInput{Name: "正常", ListedAt: listed, AvgAmount20D: 1e8, TurnoverRate: 5}, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ok, reason := ApplyStockFilter(tc.input, cfg)
			if ok != tc.wantOK || reason != tc.want {
				t.Fatalf("got ok=%v reason=%q, want %v/%q", ok, reason, tc.wantOK, tc.want)
			}
		})
	}
}

func TestScreen_ApplyStockFilterUsesRunDateForListingAge(t *testing.T) {
	cfg := DefaultSelectionFilterConfig()
	listed := time.Date(2025, 12, 15, 0, 0, 0, 0, time.UTC)
	asOf := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	ok, reason := ApplyStockFilter(StockScreenInput{
		Name:         "正常",
		ListedAt:     listed,
		AsOf:         asOf,
		AvgAmount20D: 1e8,
		TurnoverRate: 5,
	}, cfg)
	if ok || reason != "new_listing" {
		t.Fatalf("got ok=%v reason=%q, want false/new_listing", ok, reason)
	}
}

func TestScreen_ScoreStockFactorsClampsAndPenalizesChaseHigh(t *testing.T) {
	withoutChase := ScoreStockFactors(StockFactorInput{
		Trend: 80, RelativeStrength: 70, Chip: 60, Capital: 50, Fund: 40,
	}, DefaultStockFactorWeights())
	withChase := ScoreStockFactors(StockFactorInput{
		Trend: 80, RelativeStrength: 70, Chip: 60, Capital: 50, Fund: 40, ChaseHigh: 20,
	}, DefaultStockFactorWeights())
	if withoutChase < 0 || withoutChase > 100 || withChase < 0 || withChase > 100 {
		t.Fatalf("scores out of range: %v/%v", withoutChase, withChase)
	}
	if withChase >= withoutChase {
		t.Fatalf("chase-high score=%v, base=%v", withChase, withoutChase)
	}
}
