package tencent

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

const klineSample = `{"code":0,"msg":"","data":{"sz000001":{"qfqday":[["2026-07-16","10.850","10.770","10.930","10.720","800766.000"],["2026-07-17","10.750","10.780","10.880","10.720","1075499.000"]]}}}`

const klineCorporateActionSample = `{"code":0,"msg":"","data":{"sz000001":{"qfqday":[["2026-06-12","11.000","11.240","11.250","10.880","2032355.000",{"nd":"2025","fh_sh":"3.6","djr":"2026-06-11","cqr":"2026-06-12","FHcontent":"10派3.6元"}]]}}}`

func TestParseKlineDailyMapsRowsAndChangePct(t *testing.T) {
	rows, err := parseKlineDaily([]byte(klineSample), "sz000001", "000001.SZ", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d", len(rows))
	}
	if rows[1].TSCode != "000001.SZ" || rows[1].TradeDate.Format("2006-01-02") != "2026-07-17" {
		t.Fatalf("row=%+v", rows[1])
	}
	assertDecimalString(t, "open", rows[1].Open.Valid, rows[1].Open.Decimal.String(), "10.75")
	assertDecimalString(t, "close", rows[1].Close.Valid, rows[1].Close.Decimal.String(), "10.78")
	assertDecimalString(t, "high", rows[1].High.Valid, rows[1].High.Decimal.String(), "10.88")
	assertDecimalString(t, "low", rows[1].Low.Valid, rows[1].Low.Decimal.String(), "10.72")
	assertDecimalString(t, "vol", rows[1].Vol.Valid, rows[1].Vol.Decimal.String(), "1075499")
	assertDecimalString(t, "change_pct", rows[1].ChangePct.Valid, rows[1].ChangePct.Decimal.String(), "0.0929")
	if rows[0].ChangePct.Valid {
		t.Fatalf("first row should not invent change_pct: %+v", rows[0].ChangePct)
	}
}

func TestParseKlineDailyIgnoresCorporateActionMetadata(t *testing.T) {
	rows, err := parseKlineDaily([]byte(klineCorporateActionSample), "sz000001", "000001.SZ", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].TradeDate.Format("2006-01-02") != "2026-06-12" {
		t.Fatalf("rows=%+v", rows)
	}
	assertDecimalString(t, "close", rows[0].Close.Valid, rows[0].Close.Decimal.String(), "11.24")
}

func TestParseKlineDailyFiltersInclusiveDatesAfterComputingChange(t *testing.T) {
	day := time.Date(2026, 7, 17, 0, 0, 0, 0, time.Local)
	rows, err := parseKlineDaily([]byte(klineSample), "sz000001", "000001.SZ", day, day)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].TradeDate.Format("2006-01-02") != "2026-07-17" {
		t.Fatalf("rows=%+v", rows)
	}
	assertDecimalString(t, "change_pct", rows[0].ChangePct.Valid, rows[0].ChangePct.Decimal.String(), "0.0929")
}

func TestParseKlineDailyRejectsInvalidOrEmptyPayload(t *testing.T) {
	tests := []struct {
		name string
		body string
		want error
	}{
		{"non-zero code", `{"code":1,"msg":"bad","data":{}}`, source.ErrInvalidResponse},
		{"missing symbol", `{"code":0,"msg":"","data":{}}`, source.ErrInvalidResponse},
		{"empty rows", `{"code":0,"msg":"","data":{"sz000001":{"qfqday":[]}}}`, source.ErrNoData},
		{"malformed rows", `{"code":0,"msg":"","data":{"sz000001":{"qfqday":[["bad"]]}}}`, source.ErrInvalidResponse},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := parseKlineDaily([]byte(tc.body), "sz000001", "000001.SZ", time.Time{}, time.Time{})
			if !errors.Is(err, tc.want) {
				t.Fatalf("err=%v, want %v", err, tc.want)
			}
		})
	}
}

func TestFetchKlineDailyUsesTencentQFQEndpoint(t *testing.T) {
	var gotPath, gotParam string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotParam = r.URL.Query().Get("param")
		_, _ = io.WriteString(w, klineSample)
	}))
	defer srv.Close()

	src := New(ClientConfig{
		QuoteBaseURL: srv.URL,
		KlineBaseURL: srv.URL,
		Timeout:      time.Second,
	}, zap.NewNop())
	rows, err := src.FetchKlineDaily(context.Background(), "000001.SZ", time.Time{}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/appstock/app/fqkline/get" {
		t.Fatalf("path=%q", gotPath)
	}
	if gotParam != "sz000001,day,,,1500,qfq" {
		t.Fatalf("param=%q", gotParam)
	}
	if len(rows) != 2 {
		t.Fatalf("rows=%d", len(rows))
	}
}

func TestEstimateDailyLimitUsesBoundedDateSpan(t *testing.T) {
	start := time.Date(2026, 7, 1, 0, 0, 0, 0, time.Local)
	end := time.Date(2026, 7, 10, 0, 0, 0, 0, time.Local)
	if got := estimateDailyLimit(start, end); got != 20 {
		t.Fatalf("limit=%d, want 20", got)
	}
	if got := estimateDailyLimit(time.Time{}, time.Time{}); got != 1500 {
		t.Fatalf("default limit=%d", got)
	}
}
