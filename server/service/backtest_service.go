package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/backtest"
	"alphahunter/core/wshub"
	"alphahunter/model"
)

// BacktestService orchestrates one backtest run: fetch kline via
// MarketService, instantiate the requested strategy, run the pure
// engine, persist the run + child trades (Phase G12.3).
//
// As of Phase G13.1 the service exposes two entry points:
//
//   - Run(ctx, req)      — synchronous; writes a finished row.
//   - RunAsync(ctx, req) — fire-and-forget; writes a "pending" row,
//     returns its ID immediately, then runs in a background
//     goroutine that updates the row to "running" →
//     "success" / "failed". Use the returned ID with
//     GetByID(ctx, id) to poll.
//
// The async path shares the "validate + kline + engine" core with
// the sync path via executeBacktest(); persistence is the only
// difference (Create new row vs. UPDATE existing pending row).
//
// Phase G22.7: BacktestService may also publish progress events to
// a JobPublisher (the wshub-backed websocket hub). Emission is
// opt-in via SetPublisher; if no publisher is set the service
// behaves exactly as before. The publisher is only used on the
// async path — sync runs are not subscribed to.
type BacktestService struct {
	db   *gorm.DB
	mkt  *MarketService // for kline fetch — nullable (caller degrades to error)
	log  *zap.Logger
	wg   sync.WaitGroup // tracks in-flight async workers

	// publishProgress is called from the async worker at every
	// state transition. nil = no emission (sync runs + tests
	// that don't care about progress). main.go wires the bus-
	// backed publisher after both InitBacktestService and
	// InitJobHub have run.
	publishProgress JobPublisher
}

// NewBacktestService wires the service. db is required, mkt is
// optional (nil → kline fetch will return ErrBadRequest at runtime).
func NewBacktestService(db *gorm.DB, mkt *MarketService, log *zap.Logger) *BacktestService {
	if db == nil {
		panic("service.BacktestService: db is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &BacktestService{db: db, mkt: mkt, log: log}
}

// SetPublisher installs a JobPublisher for the async path. Pass
// nil to disable emission. Safe to call once at boot; the field
// is read by the worker goroutine, not mutated after the service
// starts taking traffic.
//
// Why an interface (and not a *BusJobPublisher concrete type):
// unit tests can pass a recording stub to assert "after
// RunAsync, the publisher was called with these events". The
// production path uses *BusJobPublisher which wraps a real hub.
func (s *BacktestService) SetPublisher(p JobPublisher) {
	s.publishProgress = p
}

// emitProgress is a thin wrapper that swallows nil-publisher
// cases. Used by executeAsyncRun + RunAsync at every state
// transition to push progress events to subscribed WS clients
// (Phase G22.7). The progress float is a coarse 0.0 / 1.0
// indicator — the G22.7 work is intentionally minimal
// (started/completed/failed) and not a streaming progress bar.
// A future phase can add a 0.6 mid-checkpoint between
// kline-fetch and engine-run if dashboards need finer
// granularity.
//
// All calls go through this helper so the "is the publisher
// wired?" check lives in exactly one place.
func (s *BacktestService) emitProgress(ctx context.Context, ev wshub.JobProgressEvent) {
	if s.publishProgress == nil {
		return
	}
	s.publishProgress.PublishProgress(ctx, ev)
}

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// RunRequest is the input to Run() and RunAsync().
type RunRequest struct {
	TSCode          string
	Strategy        string  // one of model.Strategy*
	StartDate       time.Time
	EndDate         time.Time
	InitialCash     float64
	AllowFractional *bool   // optional override; default true
	CommissionRate  float64 // default 0.00025
}

// RunResult is the service-level output (slimmer than the engine
// result; what we ship over HTTP).
type RunResult struct {
	Run   *model.BacktestRun       `json:"run"`
	Trades []model.BacktestTrade   `json:"trades,omitempty"`
}

// -----------------------------------------------------------------------------
// Strategy registry
// -----------------------------------------------------------------------------

// strategyFor returns the engine strategy + its name for a given
// strategy ID. The g11_signal strategy is special: it needs the
// G11 indicator pipeline to be available, so it's exposed as a
// separate method below.
func strategyFor(id string) (backtest.Strategy, error) {
	switch id {
	case model.StrategyBuyAndHold:
		return &backtest.BuyAndHoldStrategy{}, nil
	case model.StrategyMACross:
		return backtest.NewMAStrategy(5, 20), nil
	case model.StrategyRSI:
		return backtest.NewRSIStrategy(14), nil
	case model.StrategyKDJ:
		return backtest.NewKDJStrategy(9), nil
	case model.StrategyBOLlBreakout:
		return backtest.NewBOLLStrategy(20, 2), nil
	case model.StrategyG11Signal:
		return NewG11SignalStrategy(5, 20), nil
	default:
		return nil, fmt.Errorf("unknown strategy: %s", id)
	}
}

// AvailableStrategies returns the list of strategy IDs the engine
// supports. The G11 signal-driven strategy is appended when its
// prerequisite (the G11 indicator pipeline) is wired by the caller;
// here we just return the static list and let the handler layer add
// g11_signal conditionally.
func AvailableStrategies() []StrategyInfo {
	return []StrategyInfo{
		{ID: model.StrategyBuyAndHold, Name: "买入持有", Category: "benchmark"},
		{ID: model.StrategyMACross, Name: "均线交叉", Category: "trend"},
		{ID: model.StrategyRSI, Name: "RSI 反转", Category: "mean-reversion"},
		{ID: model.StrategyKDJ, Name: "KDJ 交叉", Category: "momentum"},
		{ID: model.StrategyBOLlBreakout, Name: "BOLL 突破", Category: "volatility"},
		{ID: model.StrategyG11Signal, Name: "G11 技术信号", Category: "composite"},
	}
}

// StrategyInfo is one entry in AvailableStrategies().
type StrategyInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// -----------------------------------------------------------------------------
// Run / RunAsync / List / Get
// -----------------------------------------------------------------------------

// Run executes a backtest end-to-end and persists the result
// synchronously. The returned row's status defaults to "success".
func (s *BacktestService) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	res, err := s.executeBacktest(ctx, req)
	if err != nil {
		return nil, err
	}
	run, trades, perr := s.persistRun(ctx, res.Run, res.Trades)
	if perr != nil {
		s.log.Warn("backtest persist failed",
			zap.String("ts_code", req.TSCode),
			zap.String("strategy", req.Strategy),
			zap.Error(perr))
		// Best-effort: still return the in-memory result.
	}
	return &RunResult{Run: run, Trades: trades}, nil
}

// RunAsync inserts a "pending" backtest_runs row and returns it
// immediately, then runs the backtest in a background goroutine that
// updates the row through "running" → "success" / "failed".
//
// The caller's request context is NOT propagated to the worker —
// when the HTTP handler returns, the request context is cancelled,
// which would abort the in-flight kline fetch / engine execution.
// The worker uses context.Background() instead. The handler should
// return 202 Accepted + the row id; clients poll
// GET /backtest/runs/:id until Status != "pending".
//
// Performs the cheap synchronous validations (TSCode, Strategy,
// date range) up front so the caller gets immediate feedback on
// malformed input rather than discovering it minutes later via the
// row's error_message.
//
// nil MarketService still produces a row, but it transitions
// straight to "failed" once the worker tries to fetch kline.
func (s *BacktestService) RunAsync(ctx context.Context, req RunRequest) (*model.BacktestRun, error) {
	if req.TSCode == "" {
		return nil, Wrap("RunAsync:ts-code-empty", ErrBadRequest)
	}
	if req.Strategy == "" {
		return nil, Wrap("RunAsync:strategy-empty", ErrBadRequest)
	}
	if req.StartDate.IsZero() || req.EndDate.IsZero() || !req.EndDate.After(req.StartDate) {
		return nil, Wrap("RunAsync:bad-date-range", ErrBadRequest)
	}

	pending := &model.BacktestRun{
		TSCode:          req.TSCode,
		Strategy:        req.Strategy,
		StartDate:       req.StartDate,
		EndDate:         req.EndDate,
		InitialCash:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(req.InitialCash), Valid: true},
		AllowFractional: true,
		Status:          model.BTStatusPending,
	}
	if req.AllowFractional != nil {
		pending.AllowFractional = *req.AllowFractional
	}
	if err := s.db.WithContext(ctx).Create(pending).Error; err != nil {
		return nil, Wrap("RunAsync:insert-pending", err)
	}

	// G22.7: emit a "pending" event so subscribers see the full
	// lifecycle. Note that a late subscriber (one that opens the
	// WS after the worker has already moved to "running") will
	// miss this event; they can backfill via GET
	// /backtest/runs/:id. A future "snapshot on subscribe" is
	// tracked separately.
	s.emitProgress(ctx, wshub.JobProgressEvent{
		JobID:    pending.ID,
		Kind:     "backtest",
		Status:   model.BTStatusPending,
		Progress: 0.0,
		Message:  "queued",
		TS:       time.Now(),
	})

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.executeAsyncRun(pending.ID, req)
	}()

	return pending, nil
}

// Wait blocks until all in-flight async workers finish. Returns
// immediately when no workers are active. Called from main.go's
// graceful-shutdown sequence so a SIGTERM doesn't kill a half-
// finished backtest mid-persist.
func (s *BacktestService) Wait() {
	s.wg.Wait()
}

// -----------------------------------------------------------------------------
// Shared core: executeBacktest
// -----------------------------------------------------------------------------

// executeBacktest runs the validate + kline + engine portion that
// both Run() and RunAsync() need. It returns a fully-built
// BacktestRun record (with metrics + equity curve JSON already
// encoded) plus the trade list, but does NOT write to the database
// — callers own the persistence step (Create for sync, UPDATE for
// async).
func (s *BacktestService) executeBacktest(ctx context.Context, req RunRequest) (*RunResult, error) {
	if req.TSCode == "" {
		return nil, Wrap("execute:ts-code-empty", ErrBadRequest)
	}
	if req.Strategy == "" {
		return nil, Wrap("execute:strategy-empty", ErrBadRequest)
	}
	if req.StartDate.IsZero() || req.EndDate.IsZero() || !req.EndDate.After(req.StartDate) {
		return nil, Wrap("execute:bad-date-range", ErrBadRequest)
	}
	if s.mkt == nil {
		return nil, Wrap("execute:no-market-service", ErrBadRequest)
	}
	strategy, err := strategyFor(req.Strategy)
	if err != nil {
		return nil, Wrap("execute:bad-strategy", ErrBadRequest)
	}
	bars, err := s.mkt.GetKline(ctx, req.TSCode, "daily", req.StartDate, req.EndDate)
	if err != nil {
		return nil, Wrap("execute:GetKline", err)
	}
	if len(bars) < 30 {
		return nil, Wrap(
			fmt.Sprintf("execute:insufficient-kline:%d", len(bars)),
			ErrBadRequest,
		)
	}
	allowFrac := true
	if req.AllowFractional != nil {
		allowFrac = *req.AllowFractional
	}
	engineBars := make([]backtest.KlineBar, 0, len(bars))
	for _, b := range bars {
		engineBars = append(engineBars, backtest.KlineBar{
			Date:  b.TradeTime,
			Open:  decimalToFloat(b.Open),
			High:  decimalToFloat(b.High),
			Low:   decimalToFloat(b.Low),
			Close: decimalToFloat(b.Close),
		})
	}
	result := backtest.Run(strategy, engineBars, backtest.Options{
		InitialCash:     req.InitialCash,
		AllowFractional: allowFrac,
		CommissionRate:  req.CommissionRate,
	})
	run := buildRunRecord(req, result)
	trades := convertTrades(result.Trades)
	return &RunResult{Run: run, Trades: trades}, nil
}

// executeAsyncRun is the worker goroutine body for RunAsync. It
// transitions the row through "running" → terminal state. Errors
// are written into the row's error_message column so the caller
// polling GET /backtest/runs/:id sees the failure reason without
// needing log access.
//
// The background context is used because the caller's request
// context has already been cancelled by the time this runs.
func (s *BacktestService) executeAsyncRun(jobID uint64, req RunRequest) {
	bgCtx := context.Background()
	startedAt := time.Now()
	if err := s.db.WithContext(bgCtx).
		Model(&model.BacktestRun{}).
		Where("id = ?", jobID).
		Updates(map[string]interface{}{
			"status":     model.BTStatusRunning,
			"started_at": &startedAt,
		}).Error; err != nil {
		s.log.Error("async backtest: failed to mark running",
			zap.Uint64("id", jobID),
			zap.Error(err))
		// Without the running marker we still try to finish the
		// job below — the failure-marker update is more important
		// than the running marker, and we don't want a transient
		// model hiccup to lose the outcome.
	}

	// G22.7: emit "running" AFTER the DB update so a poll of
	// /backtest/runs/:id immediately after the event sees
	// status=running, not status=pending.
	s.emitProgress(bgCtx, wshub.JobProgressEvent{
		JobID:    jobID,
		Kind:     "backtest",
		Status:   model.BTStatusRunning,
		Progress: 0.0,
		Message:  "started",
		TS:       startedAt,
	})

	res, runErr := s.executeBacktest(bgCtx, req)
	finishedAt := time.Now()
	if runErr != nil {
		s.markAsyncFailed(bgCtx, jobID, runErr, finishedAt)
		// G22.7: failed event mirrors the row state — emitted
		// AFTER markAsyncFailed returns so a follow-up poll sees
		// status=failed. Progress is 1.0 (terminal) so dashboards
		// can stop their spinners.
		s.emitProgress(bgCtx, wshub.JobProgressEvent{
			JobID:    jobID,
			Kind:     "backtest",
			Status:   model.BTStatusFailed,
			Progress: 1.0,
			Message:  runErr.Error(),
			TS:       finishedAt,
		})
		return
	}

	// Success: update the existing job row in place + insert trades
	// in a single transaction so we never leave a "success" row
	// without its child trades.
	//
	// res.Run.Metrics / EquityCurve are already JSON-encoded strings
	// (built by buildRunRecord) so we write them verbatim — no
	// second marshal, that would double-encode the quotes.
	if perr := s.db.WithContext(bgCtx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.BacktestRun{}).
			Where("id = ?", jobID).
			Updates(map[string]interface{}{
				"status":       model.BTStatusSuccess,
				"finished_at":  &finishedAt,
				"metrics":      res.Run.Metrics,
				"equity_curve": res.Run.EquityCurve,
				"final_equity": res.Run.FinalEquity,
			}).Error; err != nil {
			return fmt.Errorf("update success row: %w", err)
		}
		if len(res.Trades) > 0 {
			rows := make([]model.BacktestTrade, len(res.Trades))
			for i, t := range res.Trades {
				rows[i] = t
				rows[i].RunID = jobID
			}
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("insert trades: %w", err)
			}
		}
		return nil
	}); perr != nil {
		s.log.Error("async backtest: success path persist failed",
			zap.Uint64("id", jobID),
			zap.Error(perr))
		s.markAsyncFailed(bgCtx, jobID, perr, finishedAt)
		// Persist-failed path also gets a failed event.
		s.emitProgress(bgCtx, wshub.JobProgressEvent{
			JobID:    jobID,
			Kind:     "backtest",
			Status:   model.BTStatusFailed,
			Progress: 1.0,
			Message:  perr.Error(),
			TS:       finishedAt,
		})
		return
	}

	// G22.7: terminal "success" event after the transaction commits
	// so a follow-up poll sees status=success, not status=running.
	s.emitProgress(bgCtx, wshub.JobProgressEvent{
		JobID:    jobID,
		Kind:     "backtest",
		Status:   model.BTStatusSuccess,
		Progress: 1.0,
		Message:  "completed",
		TS:       finishedAt,
	})
}

// markAsyncFailed transitions a row to "failed" + writes
// error_message. error_message column is TEXT (max 65535 bytes in
// MySQL) so we truncate defensively.
func (s *BacktestService) markAsyncFailed(ctx context.Context, jobID uint64, runErr error, finishedAt time.Time) {
	msg := runErr.Error()
	if len(msg) > 65000 {
		msg = msg[:65000] + "...(truncated)"
	}
	if err := s.db.WithContext(ctx).
		Model(&model.BacktestRun{}).
		Where("id = ?", jobID).
		Updates(map[string]interface{}{
			"status":        model.BTStatusFailed,
			"finished_at":   &finishedAt,
			"error_message": sql.NullString{String: msg, Valid: true},
		}).Error; err != nil {
		s.log.Error("async backtest: failed to mark failed",
			zap.Uint64("id", jobID),
			zap.Error(err))
	}
}

// -----------------------------------------------------------------------------
// Persistence helpers
// -----------------------------------------------------------------------------

// persistRun writes a finished BacktestRun + its child trades in a
// single transaction. The returned trades slice is reloaded from
// the DB so the IDs assigned by auto_increment are populated.
func (s *BacktestService) persistRun(ctx context.Context, run *model.BacktestRun, trades []model.BacktestTrade) (*model.BacktestRun, []model.BacktestTrade, error) {
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(run).Error; err != nil {
			return fmt.Errorf("insert backtest_runs: %w", err)
		}
		if len(trades) > 0 {
			rows := make([]model.BacktestTrade, len(trades))
			copy(rows, trades)
			for i := range rows {
				rows[i].RunID = run.ID
			}
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("insert backtest_trades: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return run, nil, err
	}

	// Reload the trades to return ids.
	var reloaded []model.BacktestTrade
	if err := s.db.WithContext(ctx).
		Where("run_id = ?", run.ID).
		Order("trade_date asc, id asc").
		Find(&reloaded).Error; err != nil {
		return run, nil, fmt.Errorf("reload trades: %w", err)
	}
	return run, reloaded, nil
}

// buildRunRecord constructs a BacktestRun row in memory — does not
// touch the DB. Shared by executeBacktest() so sync and async paths
// produce identical row content.
func buildRunRecord(req RunRequest, r backtest.BacktestResult) *model.BacktestRun {
	metricsJSON, _ := json.Marshal(r.Metrics)
	equityJSON, _ := json.Marshal(r.Equity)
	run := &model.BacktestRun{
		TSCode:          req.TSCode,
		Strategy:        req.Strategy,
		StartDate:       req.StartDate,
		EndDate:         req.EndDate,
		InitialCash:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(req.InitialCash), Valid: true},
		AllowFractional: true,
		FinalEquity:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(r.Metrics.FinalEquity), Valid: true},
		Metrics:         string(metricsJSON),
		EquityCurve:     string(equityJSON),
		Status:          model.BTStatusSuccess,
	}
	if req.AllowFractional != nil {
		run.AllowFractional = *req.AllowFractional
	}
	return run
}

// convertTrades maps engine.Trade rows into model rows ready for
// DB insertion. RunID is left zero — callers (persistRun,
// executeAsyncRun) stamp it just before INSERT so the value
// matches the row's actual ID at insert time.
func convertTrades(src []backtest.Trade) []model.BacktestTrade {
	if len(src) == 0 {
		return nil
	}
	out := make([]model.BacktestTrade, len(src))
	for i, t := range src {
		out[i] = model.BacktestTrade{
			TradeDate:     t.Date,
			Side:          string(t.Side),
			Price:         decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.Price), Valid: true},
			Qty:           decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.Qty), Valid: true},
			Notional:      decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.Notional), Valid: true},
			Commission:    decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.Commission), Valid: true},
			CashAfter:     decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.CashAfter), Valid: true},
			PositionAfter: decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.PositionAfter), Valid: true},
			AvgCostAfter:  decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.AvgCostAfter), Valid: true},
			RealizedPnL:   decimal.NullDecimal{Decimal: decimal.NewFromFloat(t.RealizedPnL), Valid: true},
			Note:          t.Note,
		}
	}
	return out
}

// BacktestListFilter narrows List. Renamed from ListFilter to avoid
// collision with service.ListFilter in analysis_service.go.
type BacktestListFilter struct {
	TSCode   string // exact match; "" = no filter
	Strategy string // exact match; "" = no filter
	Limit    int    // 1..100, default 20
	Offset   int    // >= 0
}

// List returns recent runs newest-first.
func (s *BacktestService) List(ctx context.Context, f BacktestListFilter) ([]model.BacktestRun, int, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	q := s.db.WithContext(ctx).Model(&model.BacktestRun{})
	if f.TSCode != "" {
		q = q.Where("ts_code = ?", f.TSCode)
	}
	if f.Strategy != "" {
		q = q.Where("strategy = ?", f.Strategy)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, Wrap("List:count", err)
	}
	var rows []model.BacktestRun
	if err := q.Order("id desc").
		Limit(f.Limit).
		Offset(f.Offset).
		Find(&rows).Error; err != nil {
		return nil, 0, Wrap("List:find", err)
	}
	return rows, int(total), nil
}

// GetByID returns one run + its child trades. Returns ErrNotFound
// if missing.
func (s *BacktestService) GetByID(ctx context.Context, id uint64) (*model.BacktestRun, []model.BacktestTrade, error) {
	var run model.BacktestRun
	if err := s.db.WithContext(ctx).First(&run, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, Wrap(fmt.Sprintf("GetByID:%d", id), ErrNotFound)
		}
		return nil, nil, Wrap("GetByID", err)
	}
	var trades []model.BacktestTrade
	if err := s.db.WithContext(ctx).
		Where("run_id = ?", id).
		Order("trade_date asc, id asc").
		Find(&trades).Error; err != nil {
		return nil, nil, Wrap("GetByID:trades", err)
	}
	return &run, trades, nil
}

// decimalToFloat returns the float64 value of a NullDecimal, or 0
// when invalid.
func decimalToFloat(d decimal.NullDecimal) float64 {
	if !d.Valid {
		return 0
	}
	return d.Decimal.InexactFloat64()
}