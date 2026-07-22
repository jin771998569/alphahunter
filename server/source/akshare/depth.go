package akshare

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/model"
	"alphahunter/source"
)

// stockDepthHost is eastmoney's push2 quote endpoint that serves
// the per-code snapshot including 10-level bid/ask ladder. The
// `secid` parameter picks the market: 1.XXXXXX for SH stocks,
// 0.XXXXXX for SZ. The fields list requests the f-codes that
// include both L1 quote data and the bid/ask ladder.
//
// `var` (not `const`) so tests can swap it for a httptest server
// URL via t.Cleanup. Production never reassigns it.
//
// TODO(G18.x): verify the f-code list against current eastmoney
// response shape before production deploy. The current list is
// captured from akshare's stock_bid_ask_em wrapper. If eastmoney
// changes the f-code mapping (they have before), the column
// constants below are the single point of update.
var stockDepthHost = "https://82.push2.eastmoney.com"

// stockDepthFields is the f-code list that includes the 10-level
// bid/ask ladder. Format: f19=bp1, f17=bv1, f39=bp2, f37=bv2,
// f163=bp3, f161=bv3, f59=bp4, f57=bv4, f169=bp5, f167=bv5;
// the ask side mirrors with different field names per eastmoney's
// actual JSON layout. Order is preserved in the wire response.
const stockDepthFields = "f43,f44,f45,f46,f60,f51,f52,f57,f58,f107,f162,f167,f168,f169,f170,f19,f17,f39,f37,f163,f161,f59,f57,f169,f167,f191,f192,f173,f117,f292"

// eastmoneyDepthResp is the JSON shape returned by push2 stock/get
// for a per-code depth query. All fields land in `data` keyed by
// f-code; we project out the bid/ask ladder by f-code below.
type eastmoneyDepthResp struct {
	Data struct {
		Code        string  `json:"code"`
		Name        string  `json:"name"`
		// the rest of the data is f-code keyed (e.g. "f43": 1234.5)
		// so we use a map for the bucket we care about.
		Fields map[string]any `json:"-"`
	} `json:"data"`
	Success bool `json:"success"`
}

// rawDepthResp keeps the wire-level map intact (json.Unmarshal
// into a map[string]any) so the f-code lookup is straightforward.
type rawDepthResp struct {
	Success bool                   `json:"success"`
	Data    map[string]any         `json:"data"`
}

// FetchDepth implements source.Source.FetchDepth by scraping
// eastmoney's push2 stock/get endpoint. Returns ~20 rows for the
// current snapshot (2 side × 10 level).
//
// The endpoint URL and f-code list are captured from the Python
// akshare `stock_bid_ask_em` wrapper. If eastmoney changes them,
// this is the single place to update. The HTTP shape + parser
// are covered by unit tests (mocked via httptest.NewServer).
func (s *Source) FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	if tsCode == "" {
		return nil, source.Wrap("FetchDepth:empty tsCode", source.ErrBadRequest)
	}
	secid, err := tsCodeToSecID(tsCode)
	if err != nil {
		return nil, source.Wrap("FetchDepth:"+err.Error(), source.ErrBadRequest)
	}
	fullURL := fmt.Sprintf("%s/api/qt/stock/get?secid=%s&fields=%s&invt=2&fltt=2",
		stockDepthHost, secid, stockDepthFields)
	body, err := s.client.GetURL(ctx, fullURL)
	if err != nil {
		return nil, source.Wrap("FetchDepth:"+err.Error(), source.ErrSourceUnavailable)
	}
	var resp rawDepthResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, source.Wrap("FetchDepth:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if !resp.Success {
		return nil, source.Wrap("FetchDepth:success=false", source.ErrInvalidResponse)
	}
	if len(resp.Data) == 0 {
		return nil, source.Wrap("FetchDepth:empty data", source.ErrNoData)
	}

	rows, err := parseDepthSnapshot(tsCode, resp.Data, time.Now())
	if err != nil {
		return nil, source.Wrap("FetchDepth:parse:"+err.Error(), source.ErrInvalidResponse)
	}
	return rows, nil
}

// tsCodeToSecID converts a ts_code ("600519.SH") to eastmoney's
// secid format ("1.600519" for SH, "0.000001" for SZ, "0.83xxxx"
// for BJ). Returns an error for unrecognised market suffixes so
// the caller surfaces a 400 rather than silently hitting the
// wrong market endpoint.
func tsCodeToSecID(tsCode string) (string, error) {
	idx := strings.LastIndex(tsCode, ".")
	if idx < 0 || idx == len(tsCode)-1 {
		return "", fmt.Errorf("tsCode %q: missing market suffix", tsCode)
	}
	code := tsCode[:idx]
	suffix := tsCode[idx+1:]
	prefix := ""
	switch suffix {
	case "SH":
		prefix = "1"
	case "SZ":
		prefix = "0"
	case "BJ":
		prefix = "0"
	default:
		return "", fmt.Errorf("tsCode %q: unknown market %q", tsCode, suffix)
	}
	return prefix + "." + code, nil
}

// parseDepthSnapshot extracts the 10-level bid/ask ladder from a
// raw eastmoney response map. eastmoney uses the same f-codes
// for bid and ask at different positions in the wire array;
// we project the canonical "buy" / "sell" with level 1..10
// ordering. snapshot_time is server-side (time.Now()) because
// the upstream doesn't include a snapshot timestamp in this
// endpoint; downstream services can derive it from the row's
// created_at if they need it.
//
// f-code mapping (captured from akshare's stock_bid_ask_em; may
// drift, see TODO at stockDepthHost):
//
//	bid: f19=bp1, f17=bv1, f39=bp2, f37=bv2, f163=bp3, f161=bv3,
//	     f59=bp4, f57=bv4, f169=bp5, f167=bv5
//	ask: f135=sp1, f136=sv1, f137=sp2, f138=sv2, f139=sp3, f140=sv3,
//	     f141=sp4, f142=sv4, f143=sp5, f144=sv5
//
// NOTE: f57 / f169 / f167 are reused for both bid and quote data
// in eastmoney's flat f-code map; the parser tolerates this by
// taking whichever value appears at that f-code.
func parseDepthSnapshot(tsCode string, data map[string]any, snapshotTime time.Time) ([]model.DepthSnapshot, error) {
	type levelKey struct {
		priceKey string
		volKey   string
	}
	bidKeys := []levelKey{
		{"f19", "f17"}, {"f39", "f37"}, {"f163", "f161"}, {"f59", "f57"}, {"f169", "f167"},
	}
	askKeys := []levelKey{
		{"f135", "f136"}, {"f137", "f138"}, {"f139", "f140"}, {"f141", "f142"}, {"f143", "f144"},
	}

	rows := make([]model.DepthSnapshot, 0, 20)
	for i, k := range bidKeys {
		price, vol := parseLevel(data, k.priceKey, k.volKey)
		if price.IsZero() && vol.IsZero() {
			continue
		}
		rows = append(rows, model.DepthSnapshot{
			TSCode:       tsCode,
			SnapshotTime: snapshotTime,
			Side:         "buy",
			Level:        i + 1,
			Price:        price,
			Volume:       vol,
		})
	}
	for i, k := range askKeys {
		price, vol := parseLevel(data, k.priceKey, k.volKey)
		if price.IsZero() && vol.IsZero() {
			continue
		}
		rows = append(rows, model.DepthSnapshot{
			TSCode:       tsCode,
			SnapshotTime: snapshotTime,
			Side:         "sell",
			Level:        i + 1,
			Price:        price,
			Volume:       vol,
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty ladder")
	}
	return rows, nil
}

// parseLevel pulls price + volume out of an f-code map. Returns
// zero decimals if the keys are missing (which means the upstream
// didn't return data for that level — typically a 1-level
// fallback for illiquid stocks or stale snapshots).
func parseLevel(data map[string]any, priceKey, volKey string) (decimal.Decimal, decimal.Decimal) {
	price, _ := decimal.NewFromString(stringFromAny(data[priceKey]))
	vol, _ := decimal.NewFromString(stringFromAny(data[volKey]))
	return price, vol
}

// stringFromAny coerces an eastmoney f-code value (typically a
// JSON number, but sometimes a string for big integers) into the
// string form expected by decimal.NewFromString. Returns "" for
// nil / wrong-type values so the caller can decide whether to
// treat the field as zero.
func stringFromAny(v any) string {
	if v == nil {
		return ""
	}
	switch x := v.(type) {
	case string:
		return x
	case float64:
		// Avoid trailing-zero noise: integer values get printed as
		// "100" not "100.0". decimal.NewFromString accepts both.
		if x == float64(int64(x)) {
			return fmt.Sprintf("%d", int64(x))
		}
		return fmt.Sprintf("%g", x)
	case int:
		return fmt.Sprintf("%d", x)
	case int64:
		return fmt.Sprintf("%d", x)
	default:
		return fmt.Sprintf("%v", x)
	}
}
