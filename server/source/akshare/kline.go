package akshare

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// K-line data source: eastmoney push2his (history endpoint).
//
// The Python akshare `stock_zh_a_hist` and `stock_zh_a_hist_min_em`
// wrappers hit the same URL. We re-implement directly so the Go
// server stays pure Go (no Python dependency).
//
// Endpoint:
//   GET https://push2his.eastmoney.com/api/qt/stock/kline/get
//     ?secid=<market>.<symbol>
//     &fields1=f1,f2,f3,f4,f5,f6
//     &fields2=f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61
//     &klt=<period>     # 101=daily, 30=30min, 5=5min, ...
//     &fqt=<adj>        # 1=forward-adjusted (qfq), 2=back (hfq), 0=none
//     &beg=YYYYMMDD     # optional
//     &end=YYYYMMDD     # optional
//     &lmt=<rows>       # optional row cap
//
// Response shape:
//
//	{
//	  "rc": 0, "rt": 6,
//	  "data": {
//	    "code": "600000",
//	    "name": "...",
//	    "klines": [
//	      "YYYY-MM-DD,open,close,high,low,vol,amount,amplitude,pct,change,turnover",
//	      ...
//	    ]
//	  }
//	}
//
// Each `klines` entry is CSV. Field order in the CSV matches fields2
// (f51=date, f52=open, f53=close, f54=high, f55=low, f56=vol, f57=amount,
//  f58=amplitude, f59=pct_change, f60=change, f61=turnover_rate).

// klineFields1 is the fixed first half of fields1 (f1..f6 covers stock
// metadata like code/name/market). We don't decode those — only the
// `klines` array — so the exact list is mostly a fingerprint.
const klineFields1 = "f1,f2,f3,f4,f5,f6"

// eastmoneyUT is the fixed client token used by AkShare's current
// stock_zh_a_hist request. Eastmoney returns an empty connection for
// some history requests that omit it.
const eastmoneyUT = "7eea3edcaed734bea9cbfc24409ed989"

// klineFields2 is what we ask eastmoney to include in each kline row.
// Add/remove carefully: parseKlineRow indexes into the resulting CSV.
const klineFields2 = "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61"

// klinePath builds the URL path for the eastmoney kline endpoint.
//
// klt codes: 1=1min, 5=5min, 15=15min, 30=30min, 60=60min,
// 101=daily, 102=weekly, 103=monthly.
// fqt codes: 0=none, 1=forward-adj, 2=back-adj, 3=double-adj.
func klinePath(secid string, klt, fqt int, beg, end time.Time, lmt int) string {
	// Eastmoney is finicky about empty params (treats "" as 0 → pulls
	// way too much data). Only append when actually set.
	q := fmt.Sprintf(
		"/api/qt/stock/kline/get?secid=%s&ut=%s&fields1=%s&fields2=%s&klt=%d&fqt=%d",
		secid, eastmoneyUT, klineFields1, klineFields2, klt, fqt,
	)
	if !beg.IsZero() {
		q += "&beg=" + beg.Format("20060102")
	}
	if !end.IsZero() {
		q += "&end=" + end.Format("20060102")
	}
	if lmt > 0 {
		q += "&lmt=" + strconv.Itoa(lmt)
	}
	return q
}

// eastmoneyKlineResp is the JSON shape we care about.
type eastmoneyKlineResp struct {
	RC   int `json:"rc"`
	RT   int `json:"rt"`
	Data *struct {
		Code   string   `json:"code"`
		Name   string   `json:"name"`
		Klines []string `json:"klines"`
	} `json:"data"`
}

// ---- FetchKlineDaily ----

// FetchKlineDaily implements Source.FetchKlineDaily by calling the
// eastmoney kline endpoint with klt=101 (daily) and fqt=1 (forward-
// adjusted, the most common default in tushare-style data).
//
// tsCode must be tushare-format like "600000.SH" / "000001.SZ" /
// "830799.BJ". We split on "." and map market to eastmoney's
// market code (1=SH, 0=SZ, 0=BJ).
func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	secid, err := tsCodeToSecid(tsCode)
	if err != nil {
		return nil, source.Wrap("FetchKlineDaily:bad-tscode", source.ErrBadRequest)
	}

	// lmt caps rows eastmoney returns. We pick a generous default so
	// 1y of daily bars (~250) always fits, but a wild-card 5y query
	// (~1250) still returns fast.
	lmt := 0
	switch {
	case !end.IsZero() && !start.IsZero():
		days := int(end.Sub(start).Hours()/24) + 1
		if days > 0 {
			lmt = days + 10 // buffer for holidays
		}
	}
	if lmt == 0 {
		lmt = 1500 // ~5y of daily bars max
	}

	body, err := s.client.GetHistory(ctx, klinePath(secid, 101, 1, start, end, lmt))
	if err != nil {
		return nil, err
	}

	var resp eastmoneyKlineResp
	if err := jsonDecode(body, &resp); err != nil {
		return nil, err
	}
	if resp.RC != 0 || resp.Data == nil {
		return nil, source.Wrap("FetchKlineDaily:non-zero-rc", source.ErrInvalidResponse)
	}
	if len(resp.Data.Klines) == 0 {
		return nil, source.Wrap("FetchKlineDaily:empty", source.ErrNoData)
	}

	out := make([]model.KlineDaily, 0, len(resp.Data.Klines))
	for _, line := range resp.Data.Klines {
		k, ok := parseKlineDailyRow(line, tsCode)
		if !ok {
			s.log.Debug("skip malformed kline row",
				zap.String("ts_code", tsCode),
				zap.String("row", line),
			)
			continue
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, source.Wrap("FetchKlineDaily:all-rows-malformed", source.ErrInvalidResponse)
	}
	s.log.Info("akshare FetchKlineDaily ok",
		zap.String("ts_code", tsCode),
		zap.Int("rows", len(out)),
	)
	return out, nil
}

// parseKlineDailyRow decodes one CSV kline entry into model.KlineDaily.
//
// Field order: date,open,close,high,low,vol,amount,amplitude,pct,change,turnover
// Returns ok=false on any structural error (so caller can skip without
// aborting the whole batch).
func parseKlineDailyRow(line, tsCode string) (model.KlineDaily, bool) {
	parts := strings.Split(line, ",")
	if len(parts) < 11 {
		return model.KlineDaily{}, false
	}
	date, err := time.Parse("2006-01-02", parts[0])
	if err != nil {
		return model.KlineDaily{}, false
	}

	k := model.KlineDaily{
		TSCode:    tsCode,
		TradeDate: date,
		Open:      decimalFromString(parts[1]),
		Close:     decimalFromString(parts[2]),
		High:      decimalFromString(parts[3]),
		Low:       decimalFromString(parts[4]),
		Vol:       decimalFromString(parts[5]),
		Amount:    decimalFromString(parts[6]),
		ChangePct: decimalFromString(parts[8]),
	}
	// turnover_rate is only included when fqt=1; for fqt=0 (raw) the
	// field can be empty — keep it nullable.
	if parts[10] != "" && parts[10] != "-" {
		k.TurnoverRate = decimalFromString(parts[10])
	}
	// pre_close = close - change. Eastmoney doesn't return pre_close
	// directly; derive from change when available. Falls back to
	// "no pre_close" otherwise.
	//
	// TODO(g4-followup): this is a 回退路径 for the case where 东财
	// upstream drops the `change` field (or returns "-"). For a
	// canonical value, G5+ reconciliation against tushare's
	// `daily.pre_close` (which is authoritative) should overwrite
	// whatever we synthesize here. Keep this derivation only as a
	// best-effort placeholder until that job lands.
	if parts[9] != "" && parts[9] != "-" && k.Close.Valid {
		ch := decimalFromString(parts[9])
		if ch.Valid {
			if !ch.Decimal.IsZero() {
				pre := k.Close.Decimal.Sub(ch.Decimal)
				k.PreClose = decimal.NewNullDecimal(pre)
			} else {
				k.PreClose = k.Close
			}
		}
	}
	return k, true
}

// ---- FetchKline30M ----

// FetchKline30M implements Source.FetchKline30M by calling the same
// kline endpoint with klt=30 and fqt=0 (no adjustment — intraday bars
// are unadjusted, only EOD bars are adjusted).
//
// tradeDate is treated as a calendar date in Asia/Shanghai; the
// returned bars cover the whole trading day for that date.
//
// lmt is capped at 50 (a 30-min trading day in CN is ~8 bars; 50 is
// a safe upper bound for half-day sessions, lunch breaks, etc.).
func (s *Source) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	secid, err := tsCodeToSecid(tsCode)
	if err != nil {
		return nil, source.Wrap("FetchKline30M:bad-tscode", source.ErrBadRequest)
	}

	body, err := s.client.GetHistory(ctx, klinePath(secid, 30, 0, tradeDate, tradeDate, 50))
	if err != nil {
		return nil, err
	}

	var resp eastmoneyKlineResp
	if err := jsonDecode(body, &resp); err != nil {
		return nil, err
	}
	if resp.RC != 0 || resp.Data == nil {
		return nil, source.Wrap("FetchKline30M:non-zero-rc", source.ErrInvalidResponse)
	}
	if len(resp.Data.Klines) == 0 {
		return nil, source.Wrap("FetchKline30M:empty", source.ErrNoData)
	}

	out := make([]model.Kline30M, 0, len(resp.Data.Klines))
	for _, line := range resp.Data.Klines {
		k, ok := parseKline30MRow(line, tsCode, tradeDate)
		if !ok {
			s.log.Debug("skip malformed 30m kline row",
				zap.String("ts_code", tsCode),
				zap.String("row", line),
			)
			continue
		}
		out = append(out, k)
	}
	if len(out) == 0 {
		return nil, source.Wrap("FetchKline30M:all-rows-malformed", source.ErrInvalidResponse)
	}
	s.log.Info("akshare FetchKline30M ok",
		zap.String("ts_code", tsCode),
		zap.Int("rows", len(out)),
	)
	return out, nil
}

// parseKline30MRow decodes one CSV kline entry into model.Kline30M.
//
// Field order is the same as the daily endpoint (f51..f61). For 30m
// bars, eastmoney's "date" is the full datetime ("YYYY-MM-DD HH:MM:SS"
// in some versions, "YYYY-MM-DD" in others — we try both).
func parseKline30MRow(line, tsCode string, tradeDate time.Time) (model.Kline30M, bool) {
	parts := strings.Split(line, ",")
	if len(parts) < 7 {
		return model.Kline30M{}, false
	}

	// TradeTime: try "YYYY-MM-DD HH:MM:SS" first, then "YYYY-MM-DD".
	tt, err := time.Parse("2006-01-02 15:04:05", parts[0])
	if err != nil {
		tt, err = time.Parse("2006-01-02", parts[0])
		if err != nil {
			return model.Kline30M{}, false
		}
	}

	return model.Kline30M{
		TSCode:    tsCode,
		TradeTime: tt,
		Open:      decimalFromString(parts[1]),
		Close:     decimalFromString(parts[2]),
		High:      decimalFromString(parts[3]),
		Low:       decimalFromString(parts[4]),
		Vol:       decimalFromString(parts[5]),
		Amount:    decimalFromString(parts[6]),
	}, true
}

// ---- helpers ----

// tsCodeToSecid converts a tushare-style tsCode to eastmoney's
// "<market>.<symbol>" secid.
//
//	600000.SH -> 1.600000
//	000001.SZ -> 0.000001
//	830799.BJ -> 0.830799
//	000300.SH -> 1.000300 (indices use the same scheme)
//
// The middle dot is part of the secid (not a separator eastmoney
// uses to mean anything).
func tsCodeToSecid(tsCode string) (string, error) {
	idx := strings.LastIndex(tsCode, ".")
	if idx < 0 || idx == len(tsCode)-1 {
		return "", fmt.Errorf("tsCode %q: missing market suffix", tsCode)
	}
	sym := tsCode[:idx]
	mkt := tsCode[idx+1:]

	var mcode int
	switch mkt {
	case "SH":
		mcode = 1
	case "SZ", "BJ":
		mcode = 0
	default:
		return "", fmt.Errorf("tsCode %q: unknown market %q", tsCode, mkt)
	}
	return strconv.Itoa(mcode) + "." + sym, nil
}
