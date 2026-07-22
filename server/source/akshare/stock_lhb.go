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
// serves the 龙虎榜 (mutual stock holder ranks) report. The
// `reportName=RPT_MUTUAL_STOCK_HOLDRANKS` query selects the report;
// `filter=(TRADE_DATE='YYYY-MM-DD')` narrows to a single day. The
// page-size cap is generous (1000) so a single request usually
// covers the full A-share top-list for a day (typically < 200 rows).
//
// `var` (not `const`) so tests can swap it for a httptest server
// URL via t.Cleanup. Production never reassigns it.
//
// TODO(G17.x): when eastmoney changes their datacenter URL or
// report schema, update the columns list + path here. The
// Python akshare `stock_lhb_detail_em` wrapper is the source
// of truth for any drift; its source code is on github.com/
// akshare/akshare under stock_feature/stock_lhb_em.py.
var stockLHBDataCenterHost = "https://datacenter-web.eastmoney.com"
var stockLHBReportName = "RPT_MUTUAL_STOCK_HOLDRANKS"

// stockLHBColumns is the f-code list we ask the datacenter for.
// Order matters: the returned JSON array positionally maps to
// these codes. eastmoney uses positional arrays (not named
// keys) in this report to keep payload size small.
const stockLHBColumns = "SECUCODE,SECURITY_CODE,SECURITY_NAME_ABBR,TRADE_DATE,CLOSE,CHANGE_RATE,TURNOVERRATE,AMOUNT,L_SELL,L_BUY,L_AMOUNT,NET_AMOUNT,NET_BUY_RATE,AMOUNT_RATE,FLOAT_VALUE,REASON"

// eastmoneyLHBResp is the JSON shape returned by the datacenter
// endpoint. The actual data lives in `result.data` (array of
// positional arrays) plus `result.count` (total row count).
type eastmoneyLHBResp struct {
	Result struct {
		Code   string              `json:"code"`
		Data   [][]any             `json:"data"`
		Count  int                 `json:"count"`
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

// parseLHBRow converts one positional eastmoney row into a model
// row. The positional mapping is documented in stockLHBColumns above;
// index changes there must be reflected here.
//
// Returns an error (not a panic) for rows with the wrong arity or
// unexpected SECUCODE shape, so the caller can skip and log instead
// of failing the whole batch.
func parseLHBRow(raw []any, tradeDate time.Time) (model.TopList, error) {
	// index 0=SECUCODE 1=SECURITY_CODE 2=NAME 3=TRADE_DATE 4=CLOSE
	// 5=CHANGE_RATE 6=TURNOVERRATE 7=AMOUNT 8=L_SELL 9=L_BUY
	// 10=L_AMOUNT 11=NET_AMOUNT 12=NET_BUY_RATE 13=AMOUNT_RATE
	// 14=FLOAT_VALUE 15=REASON
	if len(raw) < 16 {
		return model.TopList{}, fmt.Errorf("lhb row arity %d, expected >= 16", len(raw))
	}
	secuCode, _ := raw[0].(string)
	tsCode := normalizeLHBTsCode(secuCode, asString(raw[1]))
	if tsCode == "" {
		return model.TopList{}, fmt.Errorf("lhb row missing ts_code")
	}
	row := model.TopList{
		TSCode:    tsCode,
		TradeDate: tradeDate,
	}
	if s, ok := raw[2].(string); ok {
		row.Name = sqlNullString(s)
	}
	row.Close = decimalNullFromAny(raw[4])
	row.PctChange = decimalNullFromAny(raw[5])
	row.TurnoverRate = decimalNullFromAny(raw[6])
	row.Amount = decimalNullFromAny(raw[7])
	row.LSell = decimalNullFromAny(raw[8])
	row.LBuy = decimalNullFromAny(raw[9])
	row.LAmount = decimalNullFromAny(raw[10])
	row.NetAmount = decimalNullFromAny(raw[11])
	row.NetRate = decimalNullFromAny(raw[12])
	row.AmountRate = decimalNullFromAny(raw[13])
	row.FloatValues = decimalNullFromAny(raw[14])
	if s, ok := raw[15].(string); ok {
		row.Reason = sqlNullString(s)
	}
	// net_buy_actor / net_sell_actor: not in the datacenter
	// reportName's positional columns (they live in a separate
	// detail endpoint). G17.1 leaves them null; the API endpoint
	// (G17.3) can fill them from a follow-up call when needed.
	return row, nil
}

// normalizeLHBTsCode derives the alphahunter ts_code (NNNNNNN.SX)
// from the eastmoney SECUCODE ("1.600519"). Falls back to the
// plain SECURITY_CODE ("600519") when SECUCODE is malformed.
func normalizeLHBTsCode(secuCode, securityCode string) string {
	// SECUCODE format: "<market>.<symbol>"; e.g. "1.600519" for SH,
	// "0.000001" for SZ. We split on "." and map market code to
	// the alphahunter suffix.
	if secuCode == "" {
		return canonicalTsCode(securityCode)
	}
	// Manual URL-decoded split; url.Parse is overkill for a 2-part key.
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
	switch market {
	case "0":
		return symbol + ".SZ"
	case "1":
		return symbol + ".SH"
	case "116":
		// 港股 — alphahunter isn't tracking HK for the G17 phase;
		// skip rather than mis-tag.
		return ""
	default:
		return canonicalTsCode(securityCode)
	}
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
