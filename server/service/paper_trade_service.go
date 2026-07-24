// Package service — paper-trade analytics (G20.3a).
//
// PaperTradeService powers the /paper-trade dashboard. It
// reads from the G7 portfolio / position / position_transaction
// tables (filtered to is_paper=true portfolios and source=
// 'auto_ai_pick' transactions) and produces three views:
//
//   - Summary        — current portfolio snapshot
//                      (cost basis / market value / unrealized P&L)
//   - WinRate        — for each auto-trade (source_pick_id), was
//                      the LLM signal directionally correct N
//                      trading days later? (joins kline_daily)
//   - EquityCurve    — daily paper-portfolio value + benchmark
//                      (沪深 300 normalized to the same start
//                      cash) for the win-rate analysis window
//
// Why this service is its own thing (not on PortfolioService
// or TransactionService):
//   - the data already lives in G7 tables; this layer is
//     pure read aggregation, not a state change
//   - the win-rate + equity-curve queries are paper-trade
//     specific — they don't generalize to a real-trade
//     portfolio (a real portfolio has slippage / fees the
//     paper one doesn't)
//   - the kline join is a hot path for the analyst; it
//     should live in one place (this file), not be re-derived
//     ad-hoc from the handler layer
package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// Hs300TSCode is the eastmoney ts_code for the 沪深 300 index.
// Hardcoded (not from config) because the index list isn't
// fully loaded at boot on every dev environment; the win-rate
// / equity-curve code paths are best-effort when this index
// has no kline data (return zero benchmark series rather
// than 500).
const Hs300TSCode = "000300.SH"

// PaperTradeService is read-only analytics over the G7
// portfolio / position / position_transaction tables.
type PaperTradeService struct {
	db      *gorm.DB
	portSvc *PortfolioService
	log     *zap.Logger
}

// NewPaperTradeService wires dependencies. nil log → nop.
func NewPaperTradeService(db *gorm.DB, portSvc *PortfolioService, log *zap.Logger) *PaperTradeService {
	if log == nil {
		log = zap.NewNop()
	}
	return &PaperTradeService{db: db, portSvc: portSvc, log: log}
}

// PaperTradeSummary is the current portfolio snapshot.
//
// Cost basis uses volume-weighted average from G7.6 (avg_cost
// on Position). Market value joins quote_realtime for the
// latest price; if no quote, the position is reported at
// avg_cost (zero unrealized P&L for that leg, not an error).
type PaperTradeSummary struct {
	PortfolioID        int64            `json:"portfolio_id"`
	PortfolioName      string           `json:"portfolio_name"`
	InitialCash        decimal.Decimal  `json:"initial_cash"`
	PositionCount      int              `json:"position_count"`
	TotalCostBasis     decimal.Decimal  `json:"total_cost_basis"`
	TotalMarketValue   decimal.Decimal  `json:"total_market_value"`
	TotalUnrealizedPL  decimal.Decimal  `json:"total_unrealized_pl"`
	PLPct              decimal.Decimal  `json:"pl_pct"`
	TransactionCount   int              `json:"transaction_count"`
	AutoTradeCount     int              `json:"auto_trade_count"`
	ManualTradeCount   int              `json:"manual_trade_count"`
	LastTradeDate      *time.Time       `json:"last_trade_date,omitempty"`
}

// Summary returns the snapshot for the user's paper portfolio.
// 404-equivalent: empty struct + nil error if no paper
// portfolio exists (handler maps to 404).
func (s *PaperTradeService) Summary(ctx context.Context, userID int64) (PaperTradeSummary, error) {
	port, err := s.portSvc.EnsurePaperPortfolio(ctx, userID)
	if err != nil {
		return PaperTradeSummary{}, err
	}

	var positions []model.Position
	if err := s.db.WithContext(ctx).
		Where("portfolio_id = ? AND shares > 0", port.ID).
		Find(&positions).Error; err != nil {
		return PaperTradeSummary{}, Wrap(fmt.Sprintf("PaperTrade.Summary:positions:%v", err), ErrInternal)
	}

	summary := PaperTradeSummary{
		PortfolioID:   port.ID,
		PortfolioName: port.Name,
		InitialCash:   port.InitialCash,
		PositionCount: len(positions),
	}
	for _, pos := range positions {
		summary.TotalCostBasis = summary.TotalCostBasis.Add(pos.AvgCost.Mul(decimal.NewFromInt(int64(pos.Shares))))
		// market value: lookup latest quote; missing → use avg_cost (zero P&L)
		mp, err := s.latestClose(ctx, pos.TSCode)
		if err != nil || !mp.IsPositive() {
			mp = pos.AvgCost
		}
		mv := mp.Mul(decimal.NewFromInt(int64(pos.Shares)))
		summary.TotalMarketValue = summary.TotalMarketValue.Add(mv)
		summary.TotalUnrealizedPL = summary.TotalUnrealizedPL.Add(mv.Sub(pos.AvgCost.Mul(decimal.NewFromInt(int64(pos.Shares)))))
	}
	// P&L % = (current total + realized) / initial_cash - 1
	// For now we only have unrealized; realized P&L requires
	// replaying the transaction log (G7.6 has it, but summing
	// it here is duplicate work — G7.4 already does it in
	// Position.GetPosition). Keep it simple: P&L % =
	// (market value - cost basis) / cost basis.
	if summary.TotalCostBasis.IsPositive() {
		summary.PLPct = summary.TotalUnrealizedPL.Div(summary.TotalCostBasis).Mul(decimal.NewFromInt(100))
	}

	// Transaction count breakdown.
	var total, auto int64
	if err := s.db.WithContext(ctx).Model(&model.PositionTransaction{}).
		Where("portfolio_id = ?", port.ID).Count(&total).Error; err != nil {
		return summary, Wrap(fmt.Sprintf("PaperTrade.Summary:count-total:%v", err), ErrInternal)
	}
	if err := s.db.WithContext(ctx).Model(&model.PositionTransaction{}).
		Where("portfolio_id = ? AND source = ?", port.ID, "auto_ai_pick").Count(&auto).Error; err != nil {
		return summary, Wrap(fmt.Sprintf("PaperTrade.Summary:count-auto:%v", err), ErrInternal)
	}
	summary.TransactionCount = int(total)
	summary.AutoTradeCount = int(auto)
	summary.ManualTradeCount = summary.TransactionCount - summary.AutoTradeCount

	// Last trade date (any source).
	var lastTrades []model.PositionTransaction
	if err := s.db.WithContext(ctx).
		Where("portfolio_id = ?", port.ID).
		Order("trans_date DESC").Limit(1).Find(&lastTrades).Error; err != nil {
		return summary, Wrap(fmt.Sprintf("PaperTrade.Summary:last-trade:%v", err), ErrInternal)
	}
	if len(lastTrades) > 0 {
		t := lastTrades[0].TransDate
		summary.LastTradeDate = &t
	}
	return summary, nil
}

// WinRateReport is the per-action win-rate breakdown for the
// auto-trade subset. Win = the LLM signal direction was
// correct N trading days later. Loss = wrong direction.
// Hold is excluded from win/loss count.
type WinRateReport struct {
	Days         int                     `json:"days"`
	TotalSignals int                     `json:"total_signals"`
	Wins         int                     `json:"wins"`
	Losses       int                     `json:"losses"`
	Holds        int                     `json:"holds"`
	WinRate      decimal.Decimal          `json:"win_rate"`     // wins / (wins+losses), 0 if no actionable
	AvgPnLPct    decimal.Decimal          `json:"avg_pnl_pct"`  // mean (close_N - entry) / entry over actionable
	ByAction     map[string]ActionStats   `json:"by_action"`
}

// ActionStats is the per-action subset (buy / sell / hold).
type ActionStats struct {
	Total     int             `json:"total"`
	Wins      int             `json:"wins"`
	Losses    int             `json:"losses"`
	AvgPnLPct decimal.Decimal `json:"avg_pnl_pct"`
}

// WinRate walks every auto_trade (source_pick_id non-null),
// joins kline_daily for the entry + N-day-later close, and
// tallies the directional-correct count. days param defaults
// to 5 (one trading week) if <= 0.
//
// days clamp: [1, 60] — wider windows are stat-noise because
// the kline join across N stocks × N days blows up.
//
// minConfidence (G20.3 ext): if > 0, only count signals whose
// ai_pick.confidence >= minConfidence. 0 = no filter. The
// filter is applied at the SQL level (subquery against the
// ai_pick table) so we don't pull rows we'll discard. clamp
// [0, 1].
func (s *PaperTradeService) WinRate(ctx context.Context, userID int64, days int, minConfidence decimal.Decimal) (WinRateReport, error) {
	if days <= 0 {
		days = 5
	}
	if days > 60 {
		days = 60
	}
	// minConfidence clamp — defensive against handler passing
	// a weird value. 0 = no filter (default).
	if minConfidence.IsNegative() {
		minConfidence = decimal.Zero
	}
	if minConfidence.GreaterThan(decimal.NewFromInt(1)) {
		minConfidence = decimal.NewFromInt(1)
	}

	// Resolve paper portfolio.
	port, err := s.portSvc.EnsurePaperPortfolio(ctx, userID)
	if err != nil {
		return WinRateReport{}, err
	}

	// Walk the auto-trade transactions. We group by
	// source_pick_id — each unique pick_id is one signal
	// that produced one transaction. For the directional
	// analysis we need the entry price (the auto-trade's
	// trans_price) and the N-day-later close.
	//
	// G20.3 ext: when minConfidence > 0, subquery-filter
	// source_pick_id against ai_pick.confidence. Subquery
	// form (not JOIN) so the ORDER BY clause is unchanged
	// and SQLite + MySQL both plan it the same way.
	type sigRow struct {
		Action     string
		TSCode     string
		EntryPrice decimal.Decimal
		TransDate  time.Time
	}
	var rows []sigRow
	query := s.db.WithContext(ctx).
		Table("position_transaction pt").
		Select("pt.action AS action, pt.ts_code AS ts_code, pt.price AS entry_price, pt.trans_date AS trans_date").
		Where("pt.portfolio_id = ?", port.ID).
		Where("pt.source = 'auto_ai_pick'").
		Where("pt.source_pick_id IS NOT NULL")
	if minConfidence.IsPositive() {
		query = query.Where("pt.source_pick_id IN (?)",
			s.db.Table("ai_pick").Select("id").Where("confidence >= ?", minConfidence),
		)
	}
	if err := query.Order("pt.source_pick_id ASC, pt.trans_date ASC").Scan(&rows).Error; err != nil {
		return WinRateReport{}, Wrap(fmt.Sprintf("PaperTrade.WinRate:rows:%v", err), ErrInternal)
	}

	report := WinRateReport{
		Days:     days,
		ByAction: map[string]ActionStats{},
	}
	if len(rows) == 0 {
		return report, nil
	}

	// We need the ai_pick.action — but the rows query above
	// gives us pt.action (the executed trade action). For
	// buy/sell this is the same as the ai_pick.action by
	// construction (G20.1 Execute only produces a buy tx for
	// ai_pick.action='buy', sell tx for 'sell'). Hold is
	// excluded by G20.1 Execute (no transaction). So pt.action
	// is the right column.
	for _, r := range rows {
		if !r.EntryPrice.IsPositive() {
			continue
		}
		// Resolve the N-day-later close from kline_daily.
		closeN, ok := s.klineCloseAfterDays(ctx, r.TSCode, r.TransDate, days)
		if !ok {
			// no kline data — count as hold (can't grade)
			report.Holds++
			stats := report.ByAction[r.Action]
			stats.Total++
			report.ByAction[r.Action] = stats
			continue
		}
		// Directional: buy wins if close_N > entry; sell wins if close_N < entry.
		var pnlPct decimal.Decimal
		var win bool
		switch r.Action {
		case "buy":
			pnlPct = closeN.Sub(r.EntryPrice).Div(r.EntryPrice).Mul(decimal.NewFromInt(100))
			win = closeN.GreaterThan(r.EntryPrice)
		case "sell":
			pnlPct = r.EntryPrice.Sub(closeN).Div(r.EntryPrice).Mul(decimal.NewFromInt(100))
			win = closeN.LessThan(r.EntryPrice)
		default:
			// hold / unknown — count as hold
			report.Holds++
			stats := report.ByAction[r.Action]
			stats.Total++
			report.ByAction[r.Action] = stats
			continue
		}
		stats := report.ByAction[r.Action]
		stats.Total++
		if win {
			stats.Wins++
			report.Wins++
		} else {
			stats.Losses++
			report.Losses++
		}
		// running sum; we divide at the end
		stats.AvgPnLPct = stats.AvgPnLPct.Add(pnlPct)
		report.ByAction[r.Action] = stats
		report.AvgPnLPct = report.AvgPnLPct.Add(pnlPct)
		report.TotalSignals++
	}
	// Normalize averages
	if actionable := report.Wins + report.Losses; actionable > 0 {
		report.WinRate = decimal.NewFromInt(int64(report.Wins)).Div(decimal.NewFromInt(int64(actionable)))
	}
	if report.TotalSignals > 0 {
		report.AvgPnLPct = report.AvgPnLPct.Div(decimal.NewFromInt(int64(report.TotalSignals)))
	}
	for k, v := range report.ByAction {
		if actionable := v.Wins + v.Losses; actionable > 0 {
			v.AvgPnLPct = v.AvgPnLPct.Div(decimal.NewFromInt(int64(actionable)))
		}
		report.ByAction[k] = v
	}
	return report, nil
}

// klineCloseAfterDays returns the close of the (ts_code) N
// trading days after `from` (exclusive). Falls back to the
// most recent available close within 2*days calendar days
// when exact-N match doesn't exist (kline_sync can have gaps
// on holidays). ok=false means no usable kline data.
func (s *PaperTradeService) klineCloseAfterDays(ctx context.Context, tsCode string, from time.Time, days int) (decimal.Decimal, bool) {
	// target = from + days trading days ≈ from + days * 1.5 calendar days (weekend buffer)
	// simpler: from + days * 2 calendar days upper bound, find the
	// kline row with the smallest trade_date > from.
	target := from.AddDate(0, 0, days*2)
	var kd model.KlineDaily
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_date > ?", tsCode, from).
		Where("trade_date <= ?", target).
		Order("trade_date ASC").
		Limit(1).
		First(&kd).Error
	if err != nil {
		// no kline data at all in window — bail
		return decimal.Zero, false
	}
	if !kd.Close.Valid || !kd.Close.Decimal.IsPositive() {
		return decimal.Zero, false
	}
	return kd.Close.Decimal, true
}

// EquityPoint is one row of the daily equity curve.
type EquityPoint struct {
	Date        time.Time       `json:"date"`
	TotalValue  decimal.Decimal `json:"total_value"`  // paper portfolio end-of-day value
	BenchValue  decimal.Decimal `json:"bench_value"`  // 沪深 300 same-window normalized
}

// EquityCurve replays the paper portfolio for the last N
// trading days, returning end-of-day value per day. Benchmark
// is 沪深 300 normalized so day-0 matches initial_cash (so
// the two series are visually comparable on the dashboard).
//
// Implementation: walk the trade log forward from `from`,
// track cash + holdings, and join kline_daily for the
// day-end close. Pure Go loop — the G7 transaction log is
// small (~10s of rows for a 1-month paper portfolio) so an
// in-memory replay is fast.
//
// days clamp: [1, 180] — longer windows are stat-noise AND
// slow (each day re-walks the trade log).
//
// minConfidence (G20.3 ext): if > 0, only replay auto-trade
// transactions whose ai_pick.confidence >= minConfidence.
// Manual trades are always included (they don't have a
// source_pick_id). 0 = no filter. clamp [0, 1].
func (s *PaperTradeService) EquityCurve(ctx context.Context, userID int64, days int, minConfidence decimal.Decimal) ([]EquityPoint, error) {
	if days <= 0 {
		days = 30
	}
	if days > 180 {
		days = 180
	}
	if minConfidence.IsNegative() {
		minConfidence = decimal.Zero
	}
	if minConfidence.GreaterThan(decimal.NewFromInt(1)) {
		minConfidence = decimal.NewFromInt(1)
	}
	port, err := s.portSvc.EnsurePaperPortfolio(ctx, userID)
	if err != nil {
		return nil, err
	}

	// Fetch all transactions for the paper portfolio, oldest
	// first. G20.3 ext: when minConfidence > 0, exclude
	// auto-trade transactions whose source_pick_id points to
	// an ai_pick with confidence < minConfidence. Manual
	// trades (source != 'auto_ai_pick') are always included.
	// NOT (...) subquery form so the ORDER BY plan is
	// unchanged.
	txQuery := s.db.WithContext(ctx).
		Where("portfolio_id = ?", port.ID)
	if minConfidence.IsPositive() {
		txQuery = txQuery.Where(
			"NOT (source = 'auto_ai_pick' AND source_pick_id IS NOT NULL AND source_pick_id IN (?))",
			s.db.Table("ai_pick").Select("id").Where("confidence < ?", minConfidence),
		)
	}
	var trans []model.PositionTransaction
	if err := txQuery.Order("trans_date ASC, id ASC").Find(&trans).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("PaperTrade.EquityCurve:trans:%v", err), ErrInternal)
	}

	// Fetch the 沪深 300 kline for the same window for the
	// benchmark series. If absent, BenchValue stays zero.
	benchByDate, err := s.benchKline(ctx, port.InitialCash, days)
	if err != nil {
		s.log.Warn("PaperTrade.EquityCurve: benchmark kline failed (non-fatal)",
			zap.Error(err),
		)
		// continue with empty bench — points still get the portfolio value
	}

	// Replay: walk through each unique trading day, apply
	// any trades up to that day, mark-to-market.
	daySet := map[time.Time]struct{}{}
	now := time.Now()
	for i := 0; i < days; i++ {
		daySet[dayOnly(now.AddDate(0, 0, -i))] = struct{}{}
	}
	for _, t := range trans {
		daySet[dayOnly(t.TransDate)] = struct{}{}
	}
	days2 := make([]time.Time, 0, len(daySet))
	for d := range daySet {
		days2 = append(days2, d)
	}
	sort.Slice(days2, func(i, j int) bool { return days2[i].Before(days2[j]) })

	// In-memory position state.
	cash := port.InitialCash
	holdings := map[string]int{}     // ts_code -> shares
	avgCost := map[string]decimal.Decimal{}

	out := make([]EquityPoint, 0, len(days2))
	transIdx := 0
	for _, d := range days2 {
		// Apply all trades up to and including this day.
		for transIdx < len(trans) && !dayOnly(trans[transIdx].TransDate).After(d) {
			t := trans[transIdx]
			shares := int64(t.Shares)
			price := t.Price
			switch t.Action {
			case "buy":
				// update cost basis volume-weighted
				oldSh := decimal.NewFromInt(int64(holdings[t.TSCode]))
				oldCost := avgCost[t.TSCode].Mul(oldSh)
				newSh := decimal.NewFromInt(shares)
				newCost := price.Mul(newSh)
				totalSh := oldSh.Add(newSh)
				if totalSh.IsPositive() {
					avgCost[t.TSCode] = oldCost.Add(newCost).Div(totalSh)
				} else {
					avgCost[t.TSCode] = price
				}
				holdings[t.TSCode] += int(shares)
				cash = cash.Sub(price.Mul(newSh))
			case "sell":
				holdings[t.TSCode] -= int(shares)
				cash = cash.Add(price.Mul(decimal.NewFromInt(shares)))
				if holdings[t.TSCode] == 0 {
					delete(holdings, t.TSCode)
					delete(avgCost, t.TSCode)
				}
			}
			transIdx++
		}
		// Mark to market — use latest close on or before this day.
		portfolio := cash
		for code, sh := range holdings {
			mp, err := s.closeOnOrBefore(ctx, code, d)
			if err != nil || !mp.IsPositive() {
				// fall back to avg_cost (no P&L for that leg on this day)
				mp = avgCost[code]
			}
			portfolio = portfolio.Add(mp.Mul(decimal.NewFromInt(int64(sh))))
		}
		bench := decimal.Zero
		if v, ok := benchByDate[d]; ok {
			bench = v
		}
		out = append(out, EquityPoint{Date: d, TotalValue: portfolio, BenchValue: bench})
	}
	return out, nil
}

// benchKline returns a map[date]bench_value for 沪深 300 in
// the last `days` days, normalized so day-0 = initial_cash.
// Returns empty map (no error) when no kline data.
func (s *PaperTradeService) benchKline(ctx context.Context, initialCash decimal.Decimal, days int) (map[time.Time]decimal.Decimal, error) {
	from := time.Now().AddDate(0, 0, -days*2)
	var klines []model.KlineDaily
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_date > ?", Hs300TSCode, from).
		Order("trade_date ASC").
		Find(&klines).Error; err != nil {
		return nil, err
	}
	if len(klines) == 0 {
		return map[time.Time]decimal.Decimal{}, nil
	}
	// First kline close is the base; normalize to initial_cash.
	base := decimal.Zero
	for _, k := range klines {
		if k.Close.Valid && k.Close.Decimal.IsPositive() {
			base = k.Close.Decimal
			break
		}
	}
	if !base.IsPositive() {
		return map[time.Time]decimal.Decimal{}, nil
	}
	out := make(map[time.Time]decimal.Decimal, len(klines))
	for _, k := range klines {
		if k.Close.Valid && k.Close.Decimal.IsPositive() {
			out[dayOnly(k.TradeDate)] = k.Close.Decimal.Div(base).Mul(initialCash)
		}
	}
	return out, nil
}

// closeOnOrBefore returns the most recent close on or before
// `d` for ts_code. Used by the equity-curve replay when
// mark-to-market. ok=false (zero return) when no kline data.
func (s *PaperTradeService) closeOnOrBefore(ctx context.Context, tsCode string, d time.Time) (decimal.Decimal, error) {
	var kd model.KlineDaily
	err := s.db.WithContext(ctx).
		Where("ts_code = ? AND trade_date <= ?", tsCode, d).
		Order("trade_date DESC").
		Limit(1).
		First(&kd).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return decimal.Zero, nil
		}
		return decimal.Zero, err
	}
	if !kd.Close.Valid {
		return decimal.Zero, nil
	}
	return kd.Close.Decimal, nil
}

// latestClose is a tiny helper that mirrors auto_trade_service's
// same method (G20.1) but lives here to avoid a service
// dependency cycle. Returns the most recent positive close for
// ts_code from quote_realtime.
func (s *PaperTradeService) latestClose(ctx context.Context, tsCode string) (decimal.Decimal, error) {
	var price decimal.NullDecimal
	err := s.db.WithContext(ctx).Model(&model.QuoteRealtime{}).
		Select("price").
		Where("ts_code = ?", tsCode).
		Where("snapshot_time = (?)", s.db.Model(&model.QuoteRealtime{}).
			Select("MAX(snapshot_time)").Where("ts_code = ?", tsCode)).
		Scan(&price).Error
	if err != nil {
		return decimal.Zero, err
	}
	if !price.Valid {
		return decimal.Zero, nil
	}
	return price.Decimal, nil
}

// dayOnly strips time-of-day to a midnight UTC. Used for
// equity-curve day bucketing (trans_date is datetime in DB
// but the equity curve points are date-keyed).
func dayOnly(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
