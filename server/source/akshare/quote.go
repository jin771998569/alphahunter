package akshare

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Real-time quote source: eastmoney push2 ulist.np (batch endpoint).
//
// The Python akshare `stock_zh_a_spot_em` wrapper hits the same URL.
// We call the batch endpoint (ulist.np) directly with comma-separated
// secids so one HTTP call covers up to ~50 codes; client-side chunk
// if the caller asks for more.
//
// Endpoint:
//   GET https://push2.eastmoney.com/api/qt/ulist.np/get
//     ?secids=1.600000,0.000001,0.830799
//     &fields=f12,f14,f43,f44,f45,f46,f47,f48,f50,f51,f57,f58,f60,f86,f168,f170,f171
//     &fltt=2&invt=2
//
// Response:
//
//	{
//	  "rc": 0, "rt": 6,
//	  "data": {
//	    "total": 2,
//	    "diff": [
//	      {"f12":"600000","f14":"\u6d66\u53d1\u94f6\u884c","f43":8910, "f44":9050,
//	       "f45":8880, "f46":8950, "f47":123456, "f48":10987654.0, "f50":100,
//	       "f51":200, "f57":"600000","f58":"\u6d66\u53d1\u94f6\u884c",
//	       "f60":8900, "f86":1700000000, "f168":1.12, "f170":8905, "f171":8910},
//	      ...
//	    ]
//	  }
//	}
//
// F-code semantics for prices / pct (all ×100, i.e. basis points):
//   f43 latest, f44 high, f45 low, f46 open, f60 pre_close,
//   f170 bid1, f171 ask1, f168 change_pct (already in %).
// F-code semantics for volume / amount:
//   f47 vol in 手 (1 手 = 100 shares for stocks) → we report in 手
//       (callers multiply by 100 if they want shares).
//   f48 amount in 元 (raw).
//   f50 / f51 bid1 / ask1 volume in shares (raw, not lots).
//   f86 timestamp as Unix seconds (eastmoney's standard for this
//      endpoint — for the single-stock endpoint it's ms; we only use
//      ulist.np here so seconds is the contract).

// quoteFields is the field set we ask eastmoney for. Keep this
// in sync with mapQuoteRow; if you add/remove codes, update the
// row decoder too.
const quoteFields = "f12,f14,f43,f44,f45,f46,f47,f48,f50,f51,f60,f86,f107,f168,f170,f171"

// quoteBatchSize caps how many secids we ask for in one request.
// Eastmoney starts to truncate / 503 above ~100 codes; 50 is the
// safe limit mentioned in the akshare source comments.
const quoteBatchSize = 50

// quotePath builds the URL for one batch.
func quotePath(secids []string) string {
	return "/api/qt/ulist.np/get?fltt=2&invt=2&fields=" + quoteFields +
		"&secids=" + strings.Join(secids, ",")
}

// eastmoneyUlistResp is the JSON shape we care about.
type eastmoneyUlistResp struct {
	RC   int    `json:"rc"`
	RT   int    `json:"rt"`
	Data *struct {
		Total int              `json:"total"`
		Diff  []map[string]any `json:"diff"`
	} `json:"data"`
}

// FetchQuoteRealtime implements Source.FetchQuoteRealtime via eastmoney
// push2 ulist.np. Chunks tsCodes into batches of quoteBatchSize so a
// caller asking for 500 codes doesn't blow eastmoney's request limit.
//
// Errors:
//   - source.ErrBadRequest on malformed tsCode (no market suffix).
//   - source.ErrNoData if all rows come back empty.
//   - source.ErrInvalidResponse on rc != 0 / non-JSON / bad shape.
func (s *Source) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	if len(tsCodes) == 0 {
		return nil, source.Wrap("FetchQuoteRealtime:empty-input", source.ErrNoData)
	}

	// Map tsCode -> secid once, so we can re-attach the tsCode to
	// each result row (eastmoney doesn't echo our input).
	type item struct {
		tsCode string
		secid  string
	}
	items := make([]item, 0, len(tsCodes))
	for _, c := range tsCodes {
		secid, err := tsCodeToSecid(c)
		if err != nil {
			return nil, source.Wrap(
				"FetchQuoteRealtime:bad-tscode:"+c,
				source.ErrBadRequest,
			)
		}
		items = append(items, item{tsCode: c, secid: secid})
	}

	// Snapshot time is "now" (we asked for a live snapshot); using
	// eastmoney's per-row f86 would be more accurate but eastmoney
	// sometimes returns 0 for stale rows, so we fall back to now.
	now := time.Now()

	out := make([]model.QuoteRealtime, 0, len(items))
	for start := 0; start < len(items); start += quoteBatchSize {
		end := start + quoteBatchSize
		if end > len(items) {
			end = len(items)
		}
		batch := items[start:end]

		secids := make([]string, len(batch))
		for i, b := range batch {
			secids[i] = b.secid
		}

		body, err := s.client.Get(ctx, quotePath(secids))
		if err != nil {
			return nil, err
		}

		var resp eastmoneyUlistResp
		if err := jsonDecode(body, &resp); err != nil {
			return nil, err
		}
		if resp.RC != 0 || resp.Data == nil {
			return nil, source.Wrap("FetchQuoteRealtime:non-zero-rc", source.ErrInvalidResponse)
		}

		// Build a secid -> tsCode lookup for THIS batch (eastmoney
		// returns rows in the order we asked, but defensive against
		// upstream shuffling).
		want := make(map[string]string, len(batch))
		for _, b := range batch {
			want[b.secid] = b.tsCode
		}

		for _, row := range resp.Data.Diff {
			code, _ := row["f12"].(string)
			if code == "" {
				continue
			}
			// Re-derive secid from row's market code + symbol so we
			// can match against want{}.
			rowSecid, ok := mapQuoteRowSecid(row)
			if !ok {
				continue
			}
			tsCode, ok := want[rowSecid]
			if !ok {
				// Row was returned for a secid we didn't ask for
				// (shouldn't happen, but guard anyway).
				continue
			}
			q := mapQuoteRow(row, tsCode, now)
			out = append(out, q)
		}

		s.log.Debug("akshare quote batch ok",
			zap.Int("batch_size", len(batch)),
			zap.Int("rows_so_far", len(out)),
		)
	}

	if len(out) == 0 {
		return nil, source.Wrap("FetchQuoteRealtime:empty", source.ErrNoData)
	}
	s.log.Info("akshare FetchQuoteRealtime ok",
		zap.Int("requested", len(tsCodes)),
		zap.Int("returned", len(out)),
	)
	return out, nil
}

// mapQuoteRowSecid extracts "<mcode>.<symbol>" from a row so we can
// match it to a ts_code the caller asked for.
//
// Eastmoney's ulist.np doesn't echo the secid; we rebuild it from
// f12 (symbol) + f107 (market: 1=SH, 0=SZ, 0=BJ).
func mapQuoteRowSecid(row map[string]any) (string, bool) {
	sym, _ := row["f12"].(string)
	if sym == "" {
		return "", false
	}
	mcode, _ := row["f107"].(float64)
	return strconv.Itoa(int(mcode)) + "." + sym, true
}

// mapQuoteRow decodes one ulist.np row into model.QuoteRealtime.
//
// f-codes used:
//   f12 symbol  / f14 name  / f43 price  / f44 high  / f45 low
//   f46 open    / f47 vol    / f48 amount / f50 bid_vol / f51 ask_vol
//   f60 pre_close  / f86 unix_ts  / f168 pct_change  / f170 bid1  / f171 ask1
//
// Prices and pct_change are in basis points (×100); we divide by 100
// to get yuan / percent. Volume f47 stays in 手 (caller multiplies
// by 100 if they want shares — keeping it in 手 matches tushare's
// `vol` column on `daily`).
func mapQuoteRow(row map[string]any, tsCode string, now time.Time) model.QuoteRealtime {
	q := model.QuoteRealtime{
		TSCode:       tsCode,
		SnapshotTime: now,
		Price:        decimalFromBps(row["f43"]),
		Open:         decimalFromBps(row["f46"]),
		High:         decimalFromBps(row["f44"]),
		Low:          decimalFromBps(row["f45"]),
		PreClose:     decimalFromBps(row["f60"]),
		Amount:       decimalFromAnyRaw(row["f48"]),
		Bid1:         decimalFromBps(row["f170"]),
		Ask1:         decimalFromBps(row["f171"]),
	}

	// Vol: eastmoney returns f47 in 手; we keep that convention.
	q.Vol = decimalFromAnyRaw(row["f47"])

	// Bid/Ask volume in shares (eastmoney returns raw counts, not
	// in 手). int64 because GORM column is bigint.
	if v, ok := row["f50"].(float64); ok {
		q.Bid1Vol = sqlNullInt64(int64(v))
	}
	if v, ok := row["f51"].(float64); ok {
		q.Ask1Vol = sqlNullInt64(int64(v))
	}

	// Override snapshot_time with f86 if present and non-zero.
	if ts, ok := row["f86"].(float64); ok && ts > 0 {
		// Eastmoney uses seconds in ulist.np (per the Python akshare
		// source). For the single-stock endpoint it would be ms; if
		// we ever switch endpoints, divide by 1000.
		q.SnapshotTime = time.Unix(int64(ts), 0)
	}

	return q
}

// ---- shared decimals helpers (live next to quote.go since they're
// mostly used here; kline/industry can re-use them too) ----

// decimalFromBps reads a "×100" value (basis points) and returns a
// decimal.NullDecimal divided by 100. Used for prices, pct, and
// change fields where eastmoney reports "8.91" as 891.
//
// Returns Valid=false if the value is missing / non-numeric.
func decimalFromBps(v any) decimal.NullDecimal {
	switch x := v.(type) {
	case float64:
		return decimal.NewNullDecimal(decimal.NewFromFloat(x / 100))
	case string:
		if x == "" || x == "-" {
			return decimal.NullDecimal{}
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return decimal.NewNullDecimal(decimal.NewFromFloat(f / 100))
		}
	case nil:
		return decimal.NullDecimal{}
	}
	return decimal.NullDecimal{}
}

// decimalFromAnyRaw reads a "raw" numeric value (no scaling) and
// returns a decimal.NullDecimal. Used for amount and volume (in 手)
// where eastmoney reports the number directly.
func decimalFromAnyRaw(v any) decimal.NullDecimal {
	switch x := v.(type) {
	case float64:
		return decimal.NewNullDecimal(decimal.NewFromFloat(x))
	case string:
		if x == "" || x == "-" {
			return decimal.NullDecimal{}
		}
		if f, err := strconv.ParseFloat(x, 64); err == nil {
			return decimal.NewNullDecimal(decimal.NewFromFloat(f))
		}
	}
	return decimal.NullDecimal{}
}

// sqlNullInt64 is a tiny helper to build a sql.NullInt64.
func sqlNullInt64(v int64) sql.NullInt64 { return sql.NullInt64{Int64: v, Valid: true} }
