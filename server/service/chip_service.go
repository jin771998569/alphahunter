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
	"gorm.io/gorm/clause"

	"alphahunter/indicator"
	"alphahunter/model"
)

// ChipService computes and persists chip-distribution results.
//
// It bridges indicator.CalculateChipDistribution (pure function, no
// I/O) and the persisted representation in model.ChipDistributionResult
// (one snapshot per (ts_code, as_of) row). CalculateAndUpsert is
// the canonical entry point used by the G16.3 nightly cache job
// and the G16.2 API handler; both code paths go through here so
// schema / business rules stay in one place.
//
// DB assumptions:
//   - kline_daily rows exist for ts_code (populated by G3 kline_sync).
//   - The (ts_code, as_of) pair is unique-enough for overwrite; a
//     G16.3 rerun on the same day simply replaces the existing row
//     via the conflict clause in CalculateAndUpsert.
type ChipService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewChipService wires the service. db and log may not be nil; a nil
// log is replaced with zap.NewNop() so callers can pass nil safely.
func NewChipService(db *gorm.DB, log *zap.Logger) *ChipService {
	if log == nil {
		log = zap.NewNop()
	}
	return &ChipService{db: db, log: log}
}

// Default and clamps for the calculation parameters. The constants
// match indicator.CalculateChipDistribution's own internal defaults
// but are surfaced here so the API / job layer can advertise the
// actual values without poking at the indicator package.
const (
	chipDefaultDays = 120
	chipDefaultBins = 80
	chipMinDays     = 30
	chipMaxDays     = 500
	chipMinBins     = 20
	chipMaxBins     = 300
)

// ChipBarInput adapts the persisted KlineDaily shape to the
// float64-only indicator.ChipBar. The conversion is intentionally
// in this package (not the indicator package) so the math layer
// stays free of model/decimal dependencies.
//
// Rules:
//   - Null / invalid decimal values become 0; the indicator package
//     skips bars with non-finite or non-positive fields, so a zero
//     here effectively drops the bar from the calculation.
//   - TurnoverRate is stored as a percentage (e.g. 12.34 = 12.34%);
//     the indicator expects a fraction in [0, 1], so we divide by 100.
//   - Negative or out-of-range turnovers are clamped to [0, 0.98]
//     before passing on (the indicator applies the same clamp
//     internally as a second line of defense).
func ChipBarInput(bars []model.KlineDaily) []indicator.ChipBar {
	out := make([]indicator.ChipBar, 0, len(bars))
	for _, b := range bars {
		turn := 0.0
		if b.TurnoverRate.Valid {
			turn = b.TurnoverRate.Decimal.InexactFloat64() / 100.0
		}
		if turn < 0 {
			turn = 0
		}
		if turn > 0.98 {
			turn = 0.98
		}
		out = append(out, indicator.ChipBar{
			Open:     nullDecToFloat(b.Open),
			High:     nullDecToFloat(b.High),
			Low:      nullDecToFloat(b.Low),
			Close:    nullDecToFloat(b.Close),
			Vol:      nullDecToFloat(b.Vol),
			Amount:   nullDecToFloat(b.Amount),
			Turnover: turn,
		})
	}
	return out
}

// nullDecToFloat is a tiny adapter from decimal.NullDecimal to
// float64. Kept here (not exported) because the only call site is
// the KlineDaily → indicator.ChipBar conversion above.
func nullDecToFloat(d decimal.NullDecimal) float64 {
	if !d.Valid {
		return 0
	}
	return d.Decimal.InexactFloat64()
}

// ChipRequest parameterises a chip-distribution calculation.
//
// Days is the lookback window (trading days). Bins is the histogram
// resolution. Both are clamped before use; the values stored on the
// persisted row are the clamped ones, not the requested ones, so the
// caller knows exactly what was computed.
type ChipRequest struct {
	TSCode string
	Days   int
	Bins   int
}

// normalize clamps the request to the supported ranges and fills
// in defaults for non-positive values. The empty TSCode is rejected
// via a sentinel error so the handler can map it to HTTP 400.
func (r ChipRequest) normalize() (ChipRequest, error) {
	r.TSCode = trimUpper(r.TSCode)
	if r.TSCode == "" {
		return r, ErrBadRequest
	}
	if r.Days <= 0 {
		r.Days = chipDefaultDays
	}
	if r.Days < chipMinDays {
		r.Days = chipMinDays
	}
	if r.Days > chipMaxDays {
		r.Days = chipMaxDays
	}
	if r.Bins <= 0 {
		r.Bins = chipDefaultBins
	}
	if r.Bins < chipMinBins {
		r.Bins = chipMinBins
	}
	if r.Bins > chipMaxBins {
		r.Bins = chipMaxBins
	}
	return r, nil
}

// Calculate pulls the most recent `days` daily klines for tsCode
// from kline_daily, runs the chip-distribution algorithm, and
// returns the in-memory result without persisting.
//
// Used by the G16.2 API endpoint to serve on-demand calculations
// (e.g. when the cached row is stale or the user wants a custom
// lookback window). For the standard days=120/bins=80 path, prefer
// CalculateAndUpsert + GetLatest so the nightly cache job's work
// is reused.
func (s *ChipService) Calculate(ctx context.Context, req ChipRequest) (*indicator.ChipDistribution, int, error) {
	norm, err := req.normalize()
	if err != nil {
		return nil, 0, err
	}

	klines, err := s.fetchKlines(ctx, norm.TSCode, norm.Days)
	if err != nil {
		return nil, 0, err
	}
	bars := ChipBarInput(klines)
	dist := indicator.CalculateChipDistribution(bars, norm.Bins)
	return dist, len(klines), nil
}

// CalculateAndUpsert is the write path: compute, then persist as
// the (ts_code, as_of) snapshot row. If a row already exists for
// this pair, it is overwritten (ON CONFLICT DO UPDATE in GORM terms)
// so the nightly job is idempotent.
//
// The as_of date is taken from the latest kline used in the
// calculation. When the input has no usable bars, the call returns
// a typed "not found" sentinel and does not write a row.
func (s *ChipService) CalculateAndUpsert(ctx context.Context, req ChipRequest) (*model.ChipDistributionResult, error) {
	norm, err := req.normalize()
	if err != nil {
		return nil, err
	}

	klines, err := s.fetchKlines(ctx, norm.TSCode, norm.Days)
	if err != nil {
		return nil, err
	}
	if len(klines) == 0 {
		return nil, ErrNotFound
	}

	bars := ChipBarInput(klines)
	dist := indicator.CalculateChipDistribution(bars, norm.Bins)

	row := buildRow(norm, klines[len(klines)-1].TradeDate, dist)
	if err := s.upsert(ctx, row); err != nil {
		return nil, Wrap(fmt.Sprintf("CalculateAndUpsert:%v", err), ErrInternal)
	}

	s.log.Info("chip distribution upserted",
		zap.String("ts_code", norm.TSCode),
		zap.Time("as_of", row.AsOf),
		zap.Int("days", norm.Days),
		zap.Int("bins", norm.Bins),
	)
	return row, nil
}

// GetLatest returns the most recent persisted snapshot for tsCode.
// Returns ErrNotFound if no row has been written yet (e.g. for a
// stock outside the G16.3 nightly job's coverage). The result is
// nil + ErrNotFound in that case so handlers can map it to 404.
func (s *ChipService) GetLatest(ctx context.Context, tsCode string) (*model.ChipDistributionResult, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	var row model.ChipDistributionResult
	err := s.db.WithContext(ctx).
		Where("ts_code = ?", tsCode).
		Order("as_of desc, id desc").
		First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, Wrap(fmt.Sprintf("GetLatest:%v", err), ErrInternal)
	}
	return &row, nil
}

// GetOrCalculate is the cache-aware read path used by the G16.2
// API endpoint. Tries GetLatest first; on a miss, falls through to
// CalculateAndUpsert and writes a fresh row. The `cached` return
// is true when the value came from the cache, false when it was
// computed on demand — the handler propagates this to the client
// so the UI can mark freshly-computed rows differently.
//
// Stale detection (row.as_of < latest kline trade_date) is
// deliberately NOT done here: the G16.3 nightly job refreshes the
// cache every trading day after close, so staleness is bounded to
// one session. On-demand recompute on a stale cache would burn
// DB and CPU on every request; revisit if the nightly job is ever
// disabled.
func (s *ChipService) GetOrCalculate(ctx context.Context, req ChipRequest) (*model.ChipDistributionResult, bool, error) {
	norm, err := req.normalize()
	if err != nil {
		return nil, false, err
	}
	row, err := s.GetLatest(ctx, norm.TSCode)
	if err == nil {
		return row, true, nil
	}
	if !IsNotFound(err) {
		return nil, false, err
	}
	row, err = s.CalculateAndUpsert(ctx, norm)
	if err != nil {
		return nil, false, err
	}
	return row, false, nil
}

// fetchKlines pulls the most recent `days` daily bars for tsCode in
// chronological order (oldest first), which is the order the chip
// algorithm expects (it iterates bars in time order to apply the
// per-day decay).
//
// DISTINCT trade_date defends against duplicate rows for the same
// date — possible in pathological upsert paths or manual seed data.
// Without DISTINCT, the same bar could be returned twice and throw
// off the per-day decay. The dates are plucked in a separate query
// because MySQL rejects LIMIT inside an IN subquery (ER 1235).
func (s *ChipService) fetchKlines(ctx context.Context, tsCode string, days int) ([]model.KlineDaily, error) {
	var recentDates []time.Time
	if err := s.db.WithContext(ctx).
		Table("kline_daily").
		Select("DISTINCT trade_date").
		Where("ts_code = ?", tsCode).
		Order("trade_date desc").
		Limit(days).
		Pluck("trade_date", &recentDates).Error; err != nil {
		return nil, fmt.Errorf("fetchKlines %s:dates: %w", tsCode, err)
	}
	if len(recentDates) == 0 {
		return []model.KlineDaily{}, nil
	}
	var rows []model.KlineDaily
	err := s.db.WithContext(ctx).
		Table("kline_daily AS k").
		Select("k.*").
		Where("k.ts_code = ?", tsCode).
		Where("k.trade_date IN ?", recentDates).
		Order("k.trade_date asc").
		Find(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("fetchKlines %s: %w", tsCode, err)
	}
	return rows, nil
}

// buildRow converts an indicator.ChipDistribution into a persisted
// ChipDistributionResult. JSON-encode the bins for the bins_json
// column; copy the headline metrics into plain decimal columns so
// SQL-level filtering is cheap.
func buildRow(req ChipRequest, asOf time.Time, dist *indicator.ChipDistribution) *model.ChipDistributionResult {
	row := &model.ChipDistributionResult{
		TSCode:    req.TSCode,
		AsOf:      asOf,
		Days:      req.Days,
		Bins:      req.Bins,
		CreatedAt: time.Now(),
		UpdatedAt: time.Now(),
	}
	if dist != nil {
		row.CurrentPrice = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dist.Current), Valid: dist.Current > 0}
		row.AvgCost = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dist.AvgCost), Valid: dist.AvgCost > 0}
		row.ProfitRatio = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dist.ProfitRatio), Valid: dist.ProfitRatio > 0}
		row.MinPrice = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dist.MinPrice), Valid: dist.MinPrice > 0}
		row.MaxPrice = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dist.MaxPrice), Valid: dist.MaxPrice > 0}

		bins := make([]model.ChipBinRow, 0, len(dist.Bins))
		for _, b := range dist.Bins {
			bins = append(bins, model.ChipBinRow{Price: b.Price, Ratio: b.Ratio})
		}
		// json.Marshal on a non-nil slice never errors, but we still
		// handle the path defensively to avoid storing a malformed
		// row if the encoder ever starts returning errors.
		if data, err := json.Marshal(bins); err == nil {
			row.BinsJSON = string(data)
		}
	}
	return row
}

// upsert writes the row using ON CONFLICT (ts_code, as_of) DO UPDATE
// semantics. We don't have a unique index on (ts_code, as_of) yet
// (the idx_cdr_code_asof index is on (ts_code, as_of) but not unique
// — it's a composite btree for the "latest for this code" query).
//
// Strategy: single `clause.OnConflict` upsert at the DB layer.
// Replaces the previous exists-check + Insert/Update pattern
// (G16.7) so multi-replica concurrent writes are safe — the
// unique index `uk_cdr_code_asof` serialises them and the
// loser gets updated in place. See docs/GOTCHAS.md
// "G16 筹码：多副本并发下 `CalculateAndUpsert` 存在写竞态"
// for the prior bug and the migration history.
func (s *ChipService) upsert(ctx context.Context, row *model.ChipDistributionResult) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "ts_code"},
			{Name: "as_of"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"days":          row.Days,
			"bins":          row.Bins,
			"current_price": row.CurrentPrice,
			"avg_cost":      row.AvgCost,
			"profit_ratio":  row.ProfitRatio,
			"min_price":     row.MinPrice,
			"max_price":     row.MaxPrice,
			"bins_json":     row.BinsJSON,
			"updated_at":    time.Now(),
		}),
	}).Create(row).Error
}

// trimUpper trims whitespace and uppercases a stock code so callers
// can pass user input directly without normalizing themselves.
func trimUpper(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\n') {
		s = s[1:]
	}
	for len(s) > 0 && (s[len(s)-1] == ' ' || s[len(s)-1] == '\t' || s[len(s)-1] == '\n') {
		s = s[:len(s)-1]
	}
	out := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' {
			c -= 'a' - 'A'
		}
		out[i] = c
	}
	return string(out)
}
