package baostock

import (
	"errors"
	"testing"

	"alphahunter/source"
)

func TestMapDailyKlineRow(t *testing.T) {
	got, err := mapDailyKlineRow([]string{
		"2026-09-22", "sh.600519", "1400.00", "1410.00", "1390.00", "1405.00", "120000", "168600000",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.TSCode != "600519.SH" || got.TradeDate.Format("2006-01-02") != "2026-09-22" {
		t.Fatalf("unexpected kline identity: %+v", got)
	}
	if !got.Open.Valid || got.Open.Decimal.String() != "1400" || !got.Close.Valid || got.Close.Decimal.String() != "1405" {
		t.Fatalf("unexpected prices: %+v", got)
	}
}

func TestMapDailyKlineRejectsMalformedRows(t *testing.T) {
	_, err := mapDailyKlineRow([]string{"2026-09-22", "sh.600519", "not-a-price"})
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Fatalf("err=%v, want ErrInvalidResponse", err)
	}
}
