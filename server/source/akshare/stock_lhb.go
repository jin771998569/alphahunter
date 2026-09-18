package akshare

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// stockLHBDataCenterHost is the eastmoney datacenter endpoint that
// serves the 龙虎榜 daily billboard report. The
// `reportName=RPT_DAILYBILLBOARD_DETAILS` query selects the report;
// `filter=(TRADE_DATE='YYYY-MM-DD')` narrows to a single day. The
// page-size cap is generous (1000) so a single request usually
// covers the full A-share top-list for a day (typically < 200 rows).
//
// `var` (not `const`) so tests can swap it for a httptest server
// URL via t.Cleanup. Production never reassigns it.
//
// G24.5: reportName was RPT_MUTUAL_STOCK_HOLDRANKS (沪深港通持股
// 排行 — a completely different dataset) and every query returned
// success=false. RPT_DAILYBILLBOARD_DETAILS is the report akshare's
// stock_lhb_detail_em wraps; column names verified against the live
// endpoint (columns=ALL) on 2026-09-19.
var stockLHBDataCenterHost = "https://datacenter-web.eastmoney.com"
var stockLHBReportName = "RPT_DAILYBILLBOARD_DETAILS"

// stockLHBColumns is the named-column list we ask the datacenter
// for. The response echoes rows as JSON objects keyed by these
// names (NOT positional arrays). Must stay in sync with the keys
// parseLHBRow reads.
const stockLHBColumns = "SECUCODE,SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,CLOSE_PRICE,CHANGE_RATE,TURNOVERRATE,ACCUM_AMOUNT,BILLBOARD_SELL_AMT,BILLBOARD_BUY_AMT,BILLBOARD_DEAL_AMT,BILLBOARD_NET_AMT,DEAL_NET_RATIO,DEAL_AMOUNT_RATIO,FREE_MARKET_CAP,EXPLANATION"

// eastmoneyLHBResp is the JSON shape returned by the datacenter
// endpoint. The actual data lives in `result.data` — an array of
// named-key objects — plus `result.count` (total row count).
type eastmoneyLHBResp struct {
	Result struct {
		Code  string           `json:"code"`
		Data  []map[string]any `json:"data"`
		Count int              `json:"count"`
	} `json:"result"`
	Success bool `json:"success"`
}

// FetchTopList implements source.Source.FetchTopList by scraping
// eastmoney's datacenter. Returns one TopList row per
// (ts_code, trade_date, net_buy_actor) seat combination —
// a stock hitting the top list under multiple seats gets
// multiple rows.
//
// G17.1 ships the wiring + JSON parsing. The endpoint URL and
// report schema are captured from the Python akshare
// `stock_lhb_detail_em` wrapper; if eastmoney changes them,
// this is the single place to update. The HTTP shape is
// covered by the unit test (mocked via httptest.NewServer).
func (s *Source) FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	if tradeDate.IsZero() {
		return nil, source.Wrap("FetchTopList:empty date", source.ErrBadRequest)
	}

	dateStr := tradeDate.Format("2006-01-02")
	u := fmt.Sprintf("%s/api/data/v1/get?reportName=%s&columns=%s&filter=(TRADE_DATE%%3D%%27%s%%27)&pageNumber=1&pageSize=1000",
		stockLHBDataCenterHost,
		stockLHBReportName,
		stockLHBColumns,
		dateStr,
	)
	body, err := s.client.GetURL(ctx, u)
	if err != nil {
		return nil, source.Wrap("FetchTopList:"+err.Error(), source.ErrSourceUnavailable)
	}

	var resp eastmoneyLHBResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, source.Wrap("FetchTopList:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if !resp.Success {
		return nil, source.Wrap("FetchTopList:success=false", source.ErrInvalidResponse)
	}
	if len(resp.Result.Data) == 0 {
		// Empty result for the date is a real outcome (no top-list
		// activity that day, e.g. holiday or data not yet
		// published) — return ErrNoData so callers can render a
		// "no data" state rather than masking it as success with 0
		// rows.
		return nil, source.Wrap("FetchTopList:empty for "+dateStr, source.ErrNoData)
	}

	rows := make([]model.TopList, 0, len(resp.Result.Data))
	for _, raw := range resp.Result.Data {
		row, err := parseLHBRow(raw, tradeDate)
		if err != nil {
			s.log.Warn("FetchTopList: skip malformed row",
				zap.String("trade_date", dateStr),
				zap.Error(err),
			)
			continue
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// parseLHBRow converts one eastmoney datacenter row (a named-key
// JSON object) into a model row. G24.5: the mapping previously
// assumed positional arrays AND an invented report schema — neither
// matched the real upstream, so every fetch failed with
// success=false. Column names verified against the live endpoint
// (RPT_DAILYBILLBOARD_DETAILS, columns=ALL) on 2026-09-19.
//
// Returns an error for rows with a missing/unknown SECUCODE so the
// caller can skip and log instead of failing the whole batch.
func parseLHBRow(raw map[string]any, tradeDate time.Time) (model.TopList, error) {
	secuCode, _ := raw["SECUCODE"].(string)
	tsCode := normalizeLHBTsCode(secuCode, asString(raw["SECURITY_CODE"]))
	if tsCode == "" {
		return model.TopList{}, fmt.Errorf("lhb row missing ts_code")
	}
	row := model.TopList{
		TSCode:    tsCode,
		TradeDate: tradeDate,
	}
	if s, ok := raw["SECURITY_NAME_ABBR"].(string); ok {
		row.Name = sqlNullString(s)
	}
	row.Close = decimalNullFromAny(raw["CLOSE_PRICE"])
	row.PctChange = decimalNullFromAny(raw["CHANGE_RATE"])
	row.TurnoverRate = decimalNullFromAny(raw["TURNOVERRATE"])
	// 市场总成交额 vs 龙虎榜口径：ACCUM_AMOUNT 是当日全部成交，
	// BILLBOARD_* 是上榜席位的买卖/成交/净额，DEAL_*_RATIO 是
	// 对应占比。列名是上游真实 schema，别凭印象改。
	row.Amount = decimalNullFromAny(raw["ACCUM_AMOUNT"])
	row.LSell = decimalNullFromAny(raw["BILLBOARD_SELL_AMT"])
	row.LBuy = decimalNullFromAny(raw["BILLBOARD_BUY_AMT"])
	row.LAmount = decimalNullFromAny(raw["BILLBOARD_DEAL_AMT"])
	row.NetAmount = decimalNullFromAny(raw["BILLBOARD_NET_AMT"])
	row.NetRate = decimalNullFromAny(raw["DEAL_NET_RATIO"])
	row.AmountRate = decimalNullFromAny(raw["DEAL_AMOUNT_RATIO"])
	row.FloatValues = decimalNullFromAny(raw["FREE_MARKET_CAP"])
	if s, ok := raw["EXPLANATION"].(string); ok {
		row.Reason = sqlNullString(s)
	}
	// net_buy_actor / net_sell_actor: not in the datacenter
	// reportName's positional columns (they live in a separate
	// detail endpoint). G17.1 leaves them null; the API endpoint
	// (G17.3) can fill them from a follow-up call when needed.
	return row, nil
}

// normalizeLHBTsCode derives the alphahunter ts_code (NNNNNN.SX)
// for a datacenter row. G24.5: the real RPT_DAILYBILLBOARD_DETAILS
// report already returns the suffixed form ("002528.SZ" /
// "600519.SH") in SECUCODE — pass it through. The numeric-market
// form ("1.600519") that other eastmoney APIs use is kept as a
// fallback, then the bare SECURITY_CODE ("600519") as a last resort
// (no suffix — callers validating ts_codes will reject it, which is
// better than guessing the wrong market).
func normalizeLHBTsCode(secuCode, securityCode string) string {
	// Manual split; url.Parse is overkill for a 2-part key.
	var market, symbol string
	for i, r := range secuCode {
		if r == '.' {
			market = secuCode[:i]
			symbol = secuCode[i+1:]
			break
		}
	}
	if symbol == "" {
		return canonicalTsCode(securityCode)
	}
	// Letter suffix (SZ / SH / BJ) — already canonical.
	switch symbol {
	case "SZ", "SH", "BJ":
		return secuCode
	}
	// Numeric market prefix ("1.600519") — map to suffix.
	switch market {
	case "0":
		return symbol + ".SZ"
	case "1":
		return symbol + ".SH"
	}
	return canonicalTsCode(securityCode)
}

// canonicalTsCode upper-cases the security code. It does not
// infer the market suffix from the 6-digit prefix — callers
// should pass already-suffixed codes when possible. Used as a
// fallback when SECUCODE is missing or malformed.
func canonicalTsCode(symbol string) string {
	// url.QueryUnescape handles any %XX escape in the raw field
	// (eastmoney sometimes returns HTML-escaped quotes in the
	// security code).
	if u, err := url.QueryUnescape(symbol); err == nil {
		symbol = u
	}
	return symbol
}

// asString coerces an any-typed JSON value to string. eastmoney
// mostly returns strings for textual fields, but type assertions
// are cheap insurance.
func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// sqlNullString returns a sql.NullString with Valid=true when s
// is non-empty, otherwise a zero-value (Valid=false). Keeps
// empty DB rows consistent with "absent" rather than "".
func sqlNullString(s string) sql.NullString {
	return sql.NullString{String: s, Valid: s != ""}
}

// decimalNullFromAny coerces an any-typed JSON value to
// decimal.NullDecimal. eastmoney returns numbers as JSON
// floats, so we parse to float64 then to decimal. Non-numeric
// values yield a zero (Valid=false) so the row is still written.
//
// Renamed from the original `decimalFromAny` (in stock.go) which
// returns a string; this one returns the typed value directly so
// the LHB / ZT-pool rows can land in the DB without an extra
// string→decimal parse in the service layer.
func decimalNullFromAny(v any) decimal.NullDecimal {
	switch x := v.(type) {
	case float64:
		return decimal.NullDecimal{Decimal: decimal.NewFromFloat(x), Valid: true}
	case string:
		f, err := strconv.ParseFloat(x, 64)
		if err != nil {
			return decimal.NullDecimal{}
		}
		return decimal.NullDecimal{Decimal: decimal.NewFromFloat(f), Valid: true}
	case nil:
		return decimal.NullDecimal{}
	default:
		return decimal.NullDecimal{}
	}
}
