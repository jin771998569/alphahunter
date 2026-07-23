// Package service — auto-trade (G20.1).
//
// AutoTradeService converts ai_pick signals into position_transaction
// rows in a per-user "AI 模拟盘" portfolio. The premise: we can
// grade "do LLM buy/sell signals actually make money N days later?"
// by replaying all auto-trades against historical closes. The data
// is durable (G20.2 cron writes it nightly), and the win-rate
// analysis is a future G20.x service that joins position_transaction
// (source='auto_ai_pick') with kline on (ts_code, trans_date) and
// walks forward N days.
//
// Lifecycle (one Execute call per ai_pick row):
//
//   1. hold / unknown / confidence==0 → return Action="hold" (no DB write)
//   2. buy:
//      a. EnsurePaperPortfolio(userID) — find-or-create is_paper=true portfolio
//      b. fetch latest quote_realtime close (fill price) — if missing, skip
//      c. compute shares = floor(10% * initial_cash / close), round down
//         to lot of 100 (A 股 1 手 = 100 股)
//      d. if shares == 0 → skip (insufficient cash for 1 lot)
//      e. TransactionService.Record({Action: "buy", Source: "auto_ai_pick",
//         SourcePickID: &aiPick.ID}) — G7.6 flow handles position create
//         + avg_cost volume-weighted update in a single tx
//   3. sell:
//      a. lookup position (portfolio, ts_code)
//      b. if no position → skip (can't sell what we don't hold)
//      c. TransactionService.Record({Action: "sell", Shares: position.Shares,
//         Source: "auto_ai_pick", SourcePickID: &aiPick.ID}) — sells entire
//         position, never partial. Partial sells add slippage / round-trip
//         noise; the analysis is on the signal's directional bet, not
//         position sizing.
//
// Per-call error policy: log warn + return ExecuteResult{Action: "skipped",
// Note: <reason>}; never bubble up errors to the cron (the cron logs
// the job-level success count). DB write failures inside Record do
// bubble up — those are real bugs to surface.
package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

// PositionFraction is the per-signal capital allocation. 10% of
// initial_cash per buy signal. Fixed (not user-configurable in
// G20.0) for two reasons: (1) keeps the win-rate analysis apples-to-apples
// — varying allocation would conflate "signal quality" with "sizing
// effect"; (2) avoids accidental 100% concentration if user edits
// the config to 1.0. Future: per-portfolio / per-strategy override.
const PositionFraction = "0.10"

// LotSize is A-share 1 手 = 100 股. The unit is "shares per lot",
// used to round down computed share counts to whole lots. Negotiable
// for HK / US (1 share lots) but those are out of scope for G20.0.
const LotSize = 100

// AutoTradeService is the per-call orchestrator: pick → paper
// portfolio → quote → Record. Holds references to the services
// it needs (portfolio find-or-create + transaction Record) and
// the DB handle for direct quote_realtime reads.
type AutoTradeService struct {
	db       *gorm.DB
	portSvc  *PortfolioService
	transSvc *TransactionService
	log      *zap.Logger
}

// NewAutoTradeService wires the dependencies. nil log → nop logger
// (test-friendly).
func NewAutoTradeService(db *gorm.DB, portSvc *PortfolioService, transSvc *TransactionService, log *zap.Logger) *AutoTradeService {
	if log == nil {
		log = zap.NewNop()
	}
	return &AutoTradeService{db: db, portSvc: portSvc, transSvc: transSvc, log: log}
}

// ExecuteResult is the per-pick outcome. Action is one of:
//
//   - "hold"      — pick.Action was hold/unknown/zero-confidence, no DB write
//   - "buy"       — wrote a buy transaction
//   - "sell"      — wrote a sell transaction
//   - "skipped"   — attempted a buy/sell but a precondition failed
//                   (no quote, insufficient cash for 1 lot, no position
//                   to sell). Note carries the human-readable reason.
//   - "duplicate" — same pick_id was already executed (defensive: the
//                   cron dedups via source_pick_id lookups; the service
//                   also short-circuits as a belt-and-suspenders check).
//
// TransactionID / Shares are 0 when no transaction was written.
type ExecuteResult struct {
	Action        string
	PickID        uint64
	PortfolioID   int64
	TransactionID int64
	Shares        int
	Price         decimal.Decimal
	Note          string
}

// Execute runs one pick through the auto-trade pipeline. userID
// is the recipient of the paper portfolio; in G20.0 we hardcode
// userID=1 (the seed admin from G7.8) in the cron; multi-user
// fanout is a G20.x follow-up that walks the user table.
func (s *AutoTradeService) Execute(ctx context.Context, pick model.AIPick, userID int64) (ExecuteResult, error) {
	res := ExecuteResult{PickID: pick.ID, Action: "skipped"}

	// Defensive: same pick_id already executed? The cron dedups
	// at a higher level (date range), but the service is callable
	// ad-hoc from the REST /generate endpoint, so guard here.
	if pick.ID > 0 {
		var existing int64
		err := s.db.WithContext(ctx).Model(&model.PositionTransaction{}).
			Where("source_pick_id = ?", pick.ID).
			Count(&existing).Error
		if err != nil {
			return res, Wrap(fmt.Sprintf("AutoTrade.Execute:dedup:%v", err), ErrInternal)
		}
		if existing > 0 {
			res.Action = "duplicate"
			res.Note = "pick already executed (source_pick_id match)"
			return res, nil
		}
	}

	// Action filter: only buy/sell get a transaction. hold / unknown /
	// "" → no-op with Action="hold" (the function name "hold" covers
	// all non-actionable cases; the analyst can filter on Action to
	// find real trades).
	action := pick.Action
	if action == "" {
		res.Action = "hold"
		res.Note = "empty action"
		return res, nil
	}
	switch action {
	case model.AIPickActionBuy, model.AIPickActionSell:
		// proceed
	default:
		res.Action = "hold"
		res.Note = fmt.Sprintf("non-actionable action=%q", action)
		return res, nil
	}

	// Find-or-create the paper portfolio. EnsurePaperPortfolio
	// is idempotent — safe to call on every tick.
	port, err := s.portSvc.EnsurePaperPortfolio(ctx, userID)
	if err != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.Execute:EnsurePaperPortfolio:%v", err), ErrInternal)
	}
	res.PortfolioID = port.ID

	// Fetch latest quote. quote_realtime is the periodic snapshot
	// table; subquery form dodges the SQLite time round-trip issue
	// (G19.1 gotcha) where MAX(snapshot_time) returns a TEXT.
	price, err := s.latestClose(ctx, pick.TSCode)
	if err != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.Execute:latestClose:%v", err), ErrInternal)
	}
	if !price.IsPositive() {
		res.Note = fmt.Sprintf("no quote_realtime data for %s", pick.TSCode)
		s.log.Warn("auto-trade: skipping",
			zap.String("ts_code", pick.TSCode),
			zap.String("action", action),
			zap.String("reason", res.Note),
		)
		return res, nil
	}
	res.Price = price

	switch action {
	case model.AIPickActionBuy:
		return s.executeBuy(ctx, pick, userID, port, price, res)
	case model.AIPickActionSell:
		return s.executeSell(ctx, pick, userID, port, price, res)
	}
	return res, nil
}

// executeBuy computes the share count (10% of initial_cash / price,
// rounded down to lot boundary) and records a buy transaction. If
// the round-down lands at 0 shares (price too high for 1 lot of
// 10% cash), skip with a log — don't fall back to a smaller lot,
// A 股 没有零股交易规则外的 odd-lot.
func (s *AutoTradeService) executeBuy(
	ctx context.Context, pick model.AIPick, userID int64,
	port *model.Portfolio, price decimal.Decimal, res ExecuteResult,
) (ExecuteResult, error) {
	// 10% allocation, rounded to lot.
	fraction, err := decimal.NewFromString(PositionFraction)
	if err != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.executeBuy:fraction:%v", err), ErrInternal)
	}
	notional := port.InitialCash.Mul(fraction)
	// shares = floor(notional / price)
	rawShares := notional.Div(price).IntPart()
	// round down to lot
	shares := (rawShares / int64(LotSize)) * int64(LotSize)
	if shares <= 0 {
		res.Note = fmt.Sprintf("insufficient cash for 1 lot: notional=%s price=%s", notional.String(), price.String())
		s.log.Warn("auto-trade: skipping buy",
			zap.String("ts_code", pick.TSCode),
			zap.String("reason", res.Note),
		)
		return res, nil
	}

	rec, err := s.transSvc.Record(ctx, userID, port.ID, RecordRequest{
		TSCode:       pick.TSCode,
		Action:       "buy",
		Shares:       int(shares),
		Price:        price,
		Fee:          decimal.Zero, // paper trade: no commission
		TransDate:    time.Now(),
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(pick.ID),
		Note:         fmt.Sprintf("auto-trade: ai_pick id=%d confidence=%s", pick.ID, pick.Confidence.String()),
	})
	if err != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.executeBuy:Record:%v", err), err)
	}

	res.Action = "buy"
	res.Shares = int(shares)
	res.TransactionID = rec.TransactionID
	s.log.Info("auto-trade: buy",
		zap.String("ts_code", pick.TSCode),
		zap.Int64("portfolio_id", port.ID),
		zap.Int("shares", int(shares)),
		zap.String("price", price.String()),
		zap.Uint64("pick_id", pick.ID),
	)
	return res, nil
}

// executeSell closes the entire position. No partial sells in
// G20.0 (see package doc).
func (s *AutoTradeService) executeSell(
	ctx context.Context, pick model.AIPick, userID int64,
	port *model.Portfolio, price decimal.Decimal, res ExecuteResult,
) (ExecuteResult, error) {
	var pos model.Position
	findErr := s.db.WithContext(ctx).
		Where("portfolio_id = ? AND ts_code = ?", port.ID, pick.TSCode).
		First(&pos).Error
	if errors.Is(findErr, gorm.ErrRecordNotFound) {
		res.Note = fmt.Sprintf("no position to sell for %s in paper portfolio %d", pick.TSCode, port.ID)
		s.log.Warn("auto-trade: skipping sell",
			zap.String("ts_code", pick.TSCode),
			zap.String("reason", res.Note),
		)
		return res, nil
	}
	if findErr != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.executeSell:find:%v", findErr), ErrInternal)
	}
	if pos.Shares <= 0 {
		res.Note = fmt.Sprintf("position.shares=%d (already flat) for %s", pos.Shares, pick.TSCode)
		s.log.Warn("auto-trade: skipping sell",
			zap.String("ts_code", pick.TSCode),
			zap.String("reason", res.Note),
		)
		return res, nil
	}

	rec, err := s.transSvc.Record(ctx, userID, port.ID, RecordRequest{
		TSCode:       pick.TSCode,
		Action:       "sell",
		Shares:       pos.Shares,
		Price:        price,
		Fee:          decimal.Zero,
		TransDate:    time.Now(),
		Source:       "auto_ai_pick",
		SourcePickID: pickIDPtr(pick.ID),
		Note:         fmt.Sprintf("auto-trade: ai_pick id=%d confidence=%s", pick.ID, pick.Confidence.String()),
	})
	if err != nil {
		return res, Wrap(fmt.Sprintf("AutoTrade.executeSell:Record:%v", err), err)
	}

	res.Action = "sell"
	res.Shares = pos.Shares
	res.TransactionID = rec.TransactionID
	s.log.Info("auto-trade: sell",
		zap.String("ts_code", pick.TSCode),
		zap.Int64("portfolio_id", port.ID),
		zap.Int("shares", pos.Shares),
		zap.String("price", price.String()),
		zap.Uint64("pick_id", pick.ID),
	)
	return res, nil
}

// latestClose returns the most recent non-null close from
// quote_realtime. Uses the subquery form `WHERE snapshot_time =
// (SELECT MAX(...))` — direct MAX() over a GORM .Scan into
// time.Time suffers SQLite's TEXT-round-trip issue (G19.1 gotcha)
// and returns zero. The subquery form dodges that.
func (s *AutoTradeService) latestClose(ctx context.Context, tsCode string) (decimal.Decimal, error) {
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

// pickIDPtr is a tiny helper to take the address of a uint64
// pick.ID for the SourcePickID *int64 field. The address-of
// pattern is needed because G20.0 records the FK to ai_pick.id
// as a nullable bigint; we always have a non-zero ID at this
// point (Execute is called post-GeneratePick which always
// inserts the row), so we never pass nil.
func pickIDPtr(id uint64) *int64 {
	if id == 0 {
		return nil
	}
	v := int64(id)
	return &v
}
