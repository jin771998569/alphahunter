package tencent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source"
)

func makeQuoteLine(symbol, code string, price string) string {
	fields := make([]string, 40)
	fields[0] = "51"
	fields[1] = "name"
	fields[2] = code
	fields[3] = price
	fields[4] = "10.77"
	fields[5] = "10.75"
	fields[6] = "1075499"
	fields[9] = "10.78"
	fields[10] = "2411"
	fields[19] = "10.79"
	fields[20] = "1187"
	fields[30] = "20260717161451"
	fields[33] = "10.88"
	fields[34] = "10.72"
	fields[37] = "116319"
	return fmt.Sprintf("v_%s=\"%s\";", symbol, strings.Join(fields, "~"))
}

func TestParseQuoteLineMapsLevelOneFields(t *testing.T) {
	got, err := parseQuoteLine(
		makeQuoteLine("sz000001", "000001", "10.78"),
		map[string]string{"sz000001": "000001.SZ"},
	)
	if err != nil {
		t.Fatal(err)
	}
	if got.TSCode != "000001.SZ" {
		t.Fatalf("ts_code=%q", got.TSCode)
	}
	assertDecimalString(t, "price", got.Price.Valid, got.Price.Decimal.String(), "10.78")
	assertDecimalString(t, "pre_close", got.PreClose.Valid, got.PreClose.Decimal.String(), "10.77")
	assertDecimalString(t, "open", got.Open.Valid, got.Open.Decimal.String(), "10.75")
	assertDecimalString(t, "high", got.High.Valid, got.High.Decimal.String(), "10.88")
	assertDecimalString(t, "low", got.Low.Valid, got.Low.Decimal.String(), "10.72")
	assertDecimalString(t, "vol", got.Vol.Valid, got.Vol.Decimal.String(), "1075499")
	assertDecimalString(t, "amount", got.Amount.Valid, got.Amount.Decimal.String(), "1163190000")
	assertDecimalString(t, "bid1", got.Bid1.Valid, got.Bid1.Decimal.String(), "10.78")
	assertDecimalString(t, "ask1", got.Ask1.Valid, got.Ask1.Decimal.String(), "10.79")
	if !got.Bid1Vol.Valid || got.Bid1Vol.Int64 != 2411 {
		t.Fatalf("bid1_vol=%+v", got.Bid1Vol)
	}
	if !got.Ask1Vol.Valid || got.Ask1Vol.Int64 != 1187 {
		t.Fatalf("ask1_vol=%+v", got.Ask1Vol)
	}
	if got.SnapshotTime.Format("2006-01-02 15:04:05") != "2026-07-17 16:14:51" {
		t.Fatalf("snapshot_time=%s", got.SnapshotTime)
	}
}

func TestParseQuoteLineRejectsMissingPrice(t *testing.T) {
	_, err := parseQuoteLine(
		makeQuoteLine("sz000001", "000001", "-"),
		map[string]string{"sz000001": "000001.SZ"},
	)
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Fatalf("err=%v, want ErrInvalidResponse", err)
	}
}

func TestParseQuoteLineRejectsMalformedTimestamp(t *testing.T) {
	line := makeQuoteLine("sz000001", "000001", "10.78")
	line = strings.Replace(line, "20260717161451", "bad-time", 1)
	_, err := parseQuoteLine(line, map[string]string{"sz000001": "000001.SZ"})
	if !errors.Is(err, source.ErrInvalidResponse) {
		t.Fatalf("err=%v, want ErrInvalidResponse", err)
	}
}

func TestFetchQuoteRealtimeUsesBatchEndpointAndKeepsValidRows(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_, _ = fmt.Fprintln(w, makeQuoteLine("sz000001", "000001", "10.78"))
		_, _ = fmt.Fprintln(w, makeQuoteLine("sh600519", "600519", "-"))
	}))
	defer srv.Close()

	src := New(ClientConfig{
		QuoteBaseURL: srv.URL,
		KlineBaseURL: srv.URL,
		Timeout:      time.Second,
	}, zap.NewNop())
	got, err := src.FetchQuoteRealtime(context.Background(), []string{"000001.SZ", "600519.SH"})
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/q=sz000001,sh600519" {
		t.Fatalf("path=%q", gotPath)
	}
	if len(got) != 1 || got[0].TSCode != "000001.SZ" {
		t.Fatalf("quotes=%+v", got)
	}
}

func TestFetchQuoteRealtimeRejectsEmptyInput(t *testing.T) {
	src := New(DefaultClientConfig(), zap.NewNop())
	_, err := src.FetchQuoteRealtime(context.Background(), nil)
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("err=%v, want ErrNoData", err)
	}
}

func assertDecimalString(t *testing.T, field string, valid bool, got, want string) {
	t.Helper()
	if !valid || got != want {
		t.Fatalf("%s valid=%v value=%q, want %q", field, valid, got, want)
	}
}
