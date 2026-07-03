package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/backtest"
	"alphahunter/model"
)

// BacktestService orchestrates one backtest run: fetch kline via
// MarketService, instantiate the requested strategy, run the pure
// engine, persist the run + child trades (Phase G12.3).
type BacktestService struct {
	db   *gorm.DB
	mkt  *MarketService // for kline fetch — nullable (caller degrades to error)
	log  *zap.Logger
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

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// RunRequest is the input to Run().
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
// Run / List / Get
// -----------------------------------------------------------------------------

// Run executes a backtest end-to-end and persists the result.
func (s *BacktestService) Run(ctx context.Context, req RunRequest) (*RunResult, error) {
	if req.TSCode == "" {
		return nil, Wrap("Run:ts-code-empty", ErrBadRequest)
	}
	if req.Strategy == "" {
		return nil, Wrap("Run:strategy-empty", ErrBadRequest)
	}
	if req.StartDate.IsZero() || req.EndDate.IsZero() || !req.EndDate.After(req.StartDate) {
		return nil, Wrap("Run:bad-date-range", ErrBadRequest)
	}
	if s.mkt == nil {
		return nil, Wrap("Run:no-market-service", ErrBadRequest)
	}
	strategy, err := strategyFor(req.Strategy)
	if err != nil {
		return nil, Wrap("Run:bad-strategy", ErrBadRequest)
	}
	bars, err := s.mkt.GetKline(ctx, req.TSCode, "daily", req.StartDate, req.EndDate)
	if err != nil {
		return nil, Wrap("Run:GetKline", err)
	}
	if len(bars) < 30 {
		return nil, Wrap(
			fmt.Sprintf("Run:insufficient-kline:%d", len(bars)),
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
	run, trades, perr := s.persist(ctx, req, result)
	if perr != nil {
		s.log.Warn("backtest persist failed",
			zap.String("ts_code", req.TSCode),
			zap.String("strategy", req.Strategy),
			zap.Error(perr))
		// Best-effort: still return the in-memory result.
	}
	return &RunResult{Run: run, Trades: trades}, nil
}

func (s *BacktestService) persist(ctx context.Context, req RunRequest, r backtest.BacktestResult) (*model.BacktestRun, []model.BacktestTrade, error) {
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
	}
	if req.AllowFractional != nil {
		run.AllowFractional = *req.AllowFractional
	}

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(run).Error; err != nil {
			return fmt.Errorf("insert backtest_runs: %w", err)
		}
		if len(r.Trades) > 0 {
			trades := make([]model.BacktestTrade, 0, len(r.Trades))
			for _, t := range r.Trades {
				trades = append(trades, model.BacktestTrade{
					RunID:         run.ID,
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
				})
			}
			if err := tx.Create(&trades).Error; err != nil {
				return fmt.Errorf("insert backtest_trades: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		return run, nil, err
	}

	// Reload the trades to return ids.
	var trades []model.BacktestTrade
	if err := s.db.WithContext(ctx).Where("run_id = ?", run.ID).Order("trade_date asc, id asc").Find(&trades).Error; err != nil {
		return run, nil, fmt.Errorf("reload trades: %w", err)
	}
	return run, trades, nil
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
	if err := s.db.WithContext(ctx).Where("run_id = ?", id).Order("trade_date asc, id asc").Find(&trades).Error; err != nil {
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