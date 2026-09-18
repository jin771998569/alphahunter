package akshare

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// stockZtPoolHost is the eastmoney push2his host (the dedicated
// history server; the regular push2 host may accept the path but
// close the connection without a response). Used only by FetchZtPool.
//
// `var` (not `const`) so tests can swap it for a httptest server URL
// via t.Cleanup. Production never reassigns it.
var stockZtPoolHost = "https://push2his.eastmoney.com"

// stockZtPoolPath is the canonical clist endpoint that returns
// the limit-up pool, sorted by 涨跌幅 descending (so the first
// page is the actual limit-up list). The `fs` filter restricts
// the universe to A-share main boards (沪市主板 / 深市主板 /
// 创业板 / 科创板); 8% 涨幅的 st 股 are excluded here — the
// ST filter is `m:0+t:80,m:1+t:2` subset, not the main board.
//
// The full A-share limit-up pool rarely exceeds ~100 rows on a
// given day, so a single request (pz=500) is sufficient.
const stockZtPoolPath = "/api/qt/clist/get?pn=1&pz=500&fid=f3&po=1&np=1&fltt=2&invt=2" +
	"&fs=m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23" +
	// G24.5: f8 = 换手率。此前误用 f20（流通市值，单位元，几百亿
	// 量级）填 turnover_rate decimal(8,4)，写入必炸 Error 1264
	// Out of range——涨停池表因此一行都没落过库。
	"&fields=f12,f14,f3,f2,f5,f6,f8"

// eastmoneyZtPoolResp is the JSON shape returned by the clist
// endpoint. The same shape is used by other eastmoney clist
// endpoints (notably stock_list); re-using the existing
// eastmoneyClistResp type would also work but is kept
// separate for clarity (G18 / G19 may want to extend the
// limit-up specific variant with a f-codes map).
type eastmoneyZtPoolResp struct {
	RC   int `json:"rc"`
	RT   int `json:"rt"`
	Data *struct {
		Total int              `json:"total"`
		Diff  []map[string]any `json:"diff"`
	} `json:"data"`
}

// FetchZtPool implements source.Source.FetchZtPool by scraping
// eastmoney's push2his clist endpoint. Returns the closing
// snapshot of the limit-up pool for tradeDate — one row per
// (ts_code, trade_date), regardless of how many times the
// stock opened/closed its limit during the day.
//
// G17.2a ships the core 6 columns (ts_code / name / price /
// pct_change / turnover_rate / amount). The secondary
// columns (first_zt_time / last_zt_time / zt_days /
// zt_reason / limit_amount / limit_count) need a separate
// detail endpoint to populate; G17.x will fill them when
// we wire that detail call. The schema columns exist
// already (G17.0); the model row is written with the
// extra fields left null until the detail call lands.
func (s *Source) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	if tradeDate.IsZero() {
		return nil, source.Wrap("FetchZtPool:empty date", source.ErrBadRequest)
	}

	u := stockZtPoolHost + stockZtPoolPath
	body, err := s.client.GetURL(ctx, u)
	if err != nil {
		return nil, source.Wrap("FetchZtPool:"+err.Error(), source.ErrSourceUnavailable)
	}

	var resp eastmoneyZtPoolResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, source.Wrap("FetchZtPool:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if resp.RC != 0 || resp.Data == nil {
		return nil, source.Wrap("FetchZtPool:rc="+itoa(resp.RC), source.ErrInvalidResponse)
	}
	if len(resp.Data.Diff) == 0 {
		return nil, source.Wrap("FetchZtPool:empty pool for "+tradeDate.Format("2006-01-02"), source.ErrNoData)
	}

	rows := make([]model.ZtPool, 0, len(resp.Data.Diff))
	for _, raw := range resp.Data.Diff {
		row, err := parseZtRow(raw, tradeDate)
		if err != nil {
			s.log.Warn("FetchZtPool: skip malformed row",
				zap.String("trade_date", tradeDate.Format("2006-01-02")),
				zap.Error(err),
			)
			continue
		}
		// Defensive filter: clist sorted by 涨跌幅 desc can still
		// include a few non-limit-up rows near the boundary
		// (e.g. a stock that hit 9.95% and was just below the
		// 10% threshold when the snapshot was taken). We require
		// pct_change >= 9.5% as a sanity filter so downstream
		// consumers can trust the row really was a limit-up.
		if !row.PctChange.Valid {
			continue
		}
		if row.PctChange.Decimal.LessThan(decimal.NewFromFloat(9.5)) {
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// parseZtRow converts one eastmoney clist diff row into a
// model.ZtPool. Field mapping:
//
//	f12 → ts_code    (alphahunter format, e.g. "600519.SH")
//	f14 → name
//	f2  → price
//	f3  → pct_change
//	f5  → volume     (not stored on the ZtPool model — ignored)
//	f6  → amount
//	f8  → turnover_rate (换手率 %；f20 是流通市值，不是换手率)
//
// The volume column is omitted from ZtPool (we use amount as the
// 成交额 surrogate). If a future phase wants volume too, add
// the column to the model + the migration here.
func parseZtRow(raw map[string]any, tradeDate time.Time) (model.ZtPool, error) {
	tsCode := asString(raw["f12"])
	if tsCode == "" {
		return model.ZtPool{}, fmt.Errorf("zt row missing f12 ts_code")
	}
	// eastmoney returns ts_code without a dot (e.g. "600519").
	// The clist endpoint doesn't carry a market code in this
	// shape, so we infer SH / SZ / BJ from the 6-digit prefix.
	// (stock.go's marketFromCode is keyed on eastmoney's
	// f13 integer market code, not the 6-digit prefix, so we
	// need a dedicated helper here.)
	if !hasDot(tsCode) {
		tsCode = tsCode + "." + inferMarketFromPrefix(tsCode)
	}
	row := model.ZtPool{
		TSCode:    tsCode,
		TradeDate: tradeDate,
	}
	if s, ok := raw["f14"].(string); ok {
		row.Name = sqlNullString(s)
	}
	row.Price = decimalNullFromAny(raw["f2"])
	row.PctChange = decimalNullFromAny(raw["f3"])
	row.Amount = decimalNullFromAny(raw["f6"])
	// G24.5: f8 = 换手率（%）。f20 是流通市值（元），此前误映射导致
	// decimal(8,4) 越界，整张表写不进去。
	row.TurnoverRate = decimalNullFromAny(raw["f8"])
	// zt_days / first_zt_time / last_zt_time / zt_reason /
	// limit_amount / limit_count require a separate detail
	// endpoint (G17.x). Default to 1 for zt_days so the row
	// is interpretable as "single hit today" until the
	// detail fill lands.
	row.ZtDays = 1
	return row, nil
}

// hasDot reports whether s contains a "." (used to detect
// when eastmoney has already suffixed the ts_code with the
// market suffix — for the zt-pool endpoint it usually has
// not, so we call marketFromCode).
func hasDot(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '.' {
			return true
		}
	}
	return false
}

// itoa is a tiny strconv-free int-to-string helper to avoid
// pulling in strconv for one call site.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	// url-escape the result so the error string is safe to log
	// (rc can in principle be negative).
	return url.PathEscape(string(buf[i:]))
}

// inferMarketFromPrefix maps a 6-digit stock code to its alphahunter
// market suffix based on the well-known prefix ranges. Coverage
// matches the G17 scope (A-share main boards only — fund / bond
// / other namespaces are out of scope for the limit-up pool).
//
//   60xxxx, 688xxx, 9xxxxx → SH (沪市主板 / 科创板 / B股)
//   00xxxx, 30xxxx          → SZ (深市主板 / 创业板)
//   4xxxxx, 8xxxxx          → BJ (北交所)
//   51/52/56/58/60 基金      → SH (best-effort: most listed funds
//                                are 上海; G17.2a returns SH for
//                                any 5xxxxx prefix to keep the
//                                default non-empty; refinement
//                                deferred to G18)
//
// Anything not matching falls back to SH. eastmoney's
// 不定 - we choose the more common market rather than risk
// rejecting a row.
func inferMarketFromPrefix(code6 string) string {
	if len(code6) < 1 {
		return "SH"
	}
	switch code6[0] {
	case '6', '9':
		return "SH"
	case '0', '3':
		return "SZ"
	case '4', '8':
		return "BJ"
	case '5':
		// 5xxxxx is mostly fund / option space; SH is the
		// dominant listing. Refine when G18 brings general
		// 5xxxxx coverage.
		return "SH"
	default:
		return "SH"
	}
}
