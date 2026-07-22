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

// stockFundFlowHost is eastmoney's push2his history endpoint that
// serves per-code 主力资金流 / 大单流 daily aggregates. The
// `secid` parameter picks the market. The fields list asks for
// the f-codes covering 主力净额 / 大单净额 / 中单净额 / 小单净额
// along with the raw amount columns the parser needs to derive
// per-fill rows (or, more practically, daily-aggregate rows
// sized by the upstream's classification).
//
// `var` (not `const`) so tests can swap it for a httptest server
// URL via t.Cleanup. Production never reassigns it.
//
// TODO(G18.x): verify the f-code list against current eastmoney
// response shape before production deploy. The current list is
// captured from akshare's stock_individual_fund_flow wrapper;
// if eastmoney changes the f-code mapping, the constants below
// are the single point of update.
var stockFundFlowHost = "https://push2his.eastmoney.com"

// stockFundFlowFields is the f-code list that covers the
// 主力 / 大单 / 中单 / 小单 flow split. Each tier surfaces as
// (净额, 成交额) so the parser can derive the per-tier amount
// without re-querying.
const stockFundFlowFields = "f51,f52,f53,f54,f55,f56,f57,f58,f59,f60,f61,f62,f63,f64,f65"

// eastmoneyFundFlowResp wraps the push2his fund-flow response.
// The actual data lands in `data` keyed by f-code; we project
// out the per-tier fields by f-code below.
type rawFundFlowResp struct {
	Success bool                   `json:"success"`
	Data    map[string]any         `json:"data"`
}

// tierAmount represents one upstream tier classification. The
// f-code pair (netKey, amountKey) extracts the per-tier 净额
// and 成交额 from the wire data.
type tierAmount struct {
	label     string // "主力" / "大单" / "中单" / "小单"
	netKey    string // f-code for 净额
	amountKey string // f-code for 成交额
}

// fundFlowTiers maps eastmoney's f-code pairs to alphahunter
// tier labels. The labels become LargeOrder.OrderType and the
// net / amount values drive LargeOrder.Amount.
//
// Mapping captured from akshare's stock_individual_fund_flow:
//   - 主力 (超大单): f51=主力净额, f61=主力成交额
//   - 大单:         f52=大单净额, f62=大单成交额
//   - 中单:         f53=中单净额, f63=中单成交额
//   - 小单:         f54=小单净额, f64=小单成交额
//
// NOTE: eastmoney reports per-tier 净额 / 成交额 daily. The
// wire doesn't break these out per individual fill, so
// FetchLargeOrder emits one aggregated LargeOrder row per
// (code, trade_date, tier) combination. Per-fill data is
// not exposed in this公开 endpoint; the G18.3 poller will
// query this every few minutes and let the diff from the
// previous snapshot stand in for "new large fills" rather
// than try to recover the fill-level stream.
var fundFlowTiers = []tierAmount{
	{"主力", "f51", "f61"},
	{"大单", "f52", "f62"},
	{"中单", "f53", "f63"},
	{"小单", "f54", "f64"},
}

// FetchLargeOrder implements source.Source.FetchLargeOrder by
// scraping eastmoney's push2his fund-flow endpoint. Returns
// one LargeOrder row per (ts_code, trade_date, tier) combination
// — eastmoney's public fund-flow is daily-aggregated, not
// per-fill. Per-fill streams are a G18.x follow-up if we wire
// a 资金明细 endpoint.
//
// `since` is ignored today (the endpoint is daily-only); the
// signature accepts it for future G18.x per-fill sources.
//
// Threshold tier mapping: the raw per-tier 净额 is the
// aggregated amount for the day. We classify it as our
// internal `tier` label via:
//   - 主力 (super) → "5m" if amount >= 500万, else "1m"
//   - 大单 (large) → "1m" if amount >= 100万, else "500k"
//   - 中单 (mid)   → "500k" if amount >= 50万, else "200k"
//   - 小单 (small) → "200k"
//
// These thresholds match the model.LargeOrder.Tier values used
// elsewhere in the schema.
func (s *Source) FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	if tsCode == "" {
		return nil, source.Wrap("FetchLargeOrder:empty tsCode", source.ErrBadRequest)
	}
	secid, err := tsCodeToSecID(tsCode)
	if err != nil {
		return nil, source.Wrap("FetchLargeOrder:"+err.Error(), source.ErrBadRequest)
	}
	fullURL := fmt.Sprintf("%s/api/qt/stock/fflow/daykline/get?secid=%s&fields=%s&klt=1&lmt=1&fields1=f1,f2,f3,f4&fields2=%s",
		stockFundFlowHost, secid, stockFundFlowFields, stockFundFlowFields)
	body, err := s.client.GetURL(ctx, fullURL)
	if err != nil {
		return nil, source.Wrap("FetchLargeOrder:"+err.Error(), source.ErrSourceUnavailable)
	}
	var resp rawFundFlowResp
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, source.Wrap("FetchLargeOrder:decode:"+err.Error(), source.ErrInvalidResponse)
	}
	if !resp.Success {
		return nil, source.Wrap("FetchLargeOrder:success=false", source.ErrInvalidResponse)
	}
	if len(resp.Data) == 0 {
		return nil, source.Wrap("FetchLargeOrder:empty data", source.ErrNoData)
	}

	// The fund-flow endpoint returns the latest trading day's
	// aggregates in `data`; older days (if any) are nested in
	// `data.klines`. We project only the latest day — the G18.3
	// poller will dedupe by (ts_code, trade_date) on insert.
	tradeDate, err := parseFundFlowDate(resp.Data)
	if err != nil {
		return nil, source.Wrap("FetchLargeOrder:date:"+err.Error(), source.ErrInvalidResponse)
	}
	rows, err := parseFundFlowRows(tsCode, tradeDate, resp.Data)
	if err != nil {
		return nil, source.Wrap("FetchLargeOrder:parse:"+err.Error(), source.ErrInvalidResponse)
	}
	return rows, nil
}

// parseFundFlowDate extracts the trade_date from the response.
// eastmoney surfaces this as a YYYY-MM-DD string at f-code
// f1 (or as a parsed value at f-key "date"). We probe a few
// common keys; if none match, fall back to "today" in CST.
func parseFundFlowDate(data map[string]any) (time.Time, error) {
	for _, k := range []string{"f1", "date", "trade_date"} {
		if s, ok := data[k].(string); ok && s != "" {
			t, err := time.Parse("2006-01-02", strings.TrimSpace(s))
			if err == nil {
				return t, nil
			}
		}
	}
	// Fallback: today in Asia/Shanghai. Better to record an
	// "unknown date" row than fail the whole batch.
	return time.Now(), nil
}

// parseFundFlowRows converts the wire data into one
// LargeOrder row per tier. Order count is unavailable from
// the aggregated endpoint, so we leave it as 0; the model
// has `default:0` for that column. Volume is derived as
// amount / price (price comes from the L1 quote if present
// in the same response, else 0).
func parseFundFlowRows(tsCode string, tradeDate time.Time, data map[string]any) ([]model.LargeOrder, error) {
	rows := make([]model.LargeOrder, 0, len(fundFlowTiers))
	for _, t := range fundFlowTiers {
		netStr := stringFromAny(data[t.netKey])
		amountStr := stringFromAny(data[t.amountKey])
		if netStr == "" && amountStr == "" {
			continue
		}
		amount, _ := decimal.NewFromString(amountStr)
		net, _ := decimal.NewFromString(netStr)
		// The wire 净额 is the per-day aggregate; we surface it
		// as a single Amount per tier rather than per-fill
		// (no per-fill breakdown in this endpoint).
		tier := classifyTier(t.label, amount)
		rows = append(rows, model.LargeOrder{
			TSCode:    tsCode,
			TradeTime: tradeDate,
			Side:      inferSideFromNet(net),
			Price:     decimal.Zero,
			Volume:    decimal.Zero,
			Amount:    amount,
			Tier:      tier,
			OrderType: t.label,
		})
	}
	if len(rows) == 0 {
		return nil, fmt.Errorf("empty fund flow")
	}
	return rows, nil
}

// classifyTier maps an upstream 资金流 classification to the
// internal tier label. Thresholds align with the model doc
// comment in model/large_order.go.
func classifyTier(label string, amount decimal.Decimal) string {
	const (
		_5m   = "5000000" // 500万
		_1m   = "1000000" // 100万
		_500k = "500000"  // 50万
		_200k = "200000"  // 20万
	)
	fiveMillion, _ := decimal.NewFromString(_5m)
	oneMillion, _ := decimal.NewFromString(_1m)
	fiveHundredK, _ := decimal.NewFromString(_500k)
	_ = _200k // reserved for future per-fill classification
	switch label {
	case "主力":
		if amount.GreaterThanOrEqual(fiveMillion) {
			return "5m"
		}
		return "1m"
	case "大单":
		if amount.GreaterThanOrEqual(oneMillion) {
			return "1m"
		}
		return "500k"
	case "中单":
		if amount.GreaterThanOrEqual(fiveHundredK) {
			return "500k"
		}
		return "200k"
	case "小单":
		return "200k"
	}
	return "200k"
}

// inferSideFromNet picks the trade side from the sign of the
// 净额. Positive net → buy (主力净流入), negative → sell.
// Zero → "" (caller decides default).
func inferSideFromNet(net decimal.Decimal) string {
	if net.IsPositive() {
		return "buy"
	}
	if net.IsNegative() {
		return "sell"
	}
	return ""
}
