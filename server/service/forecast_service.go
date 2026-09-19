package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/core/metrics"
	"alphahunter/forecast"
	"alphahunter/model"
)

const (
	defaultForecastHorizon = 1
	maxForecastRankLimit   = 100
)

// ForecastPrediction is the API-facing prediction block.
type ForecastPrediction struct {
	Direction  int16   `json:"direction"`
	ProbUp     float32 `json:"prob_up"`
	ProbDown   float32 `json:"prob_down"`
	Confidence float32 `json:"confidence"`
}

// ForecastResult is returned by GET /api/v1/forecast/:code.
type ForecastResult struct {
	TSCode       string             `json:"ts_code"`
	Horizon      int                `json:"horizon"`
	ModelName    string             `json:"model_name"`
	Version      string             `json:"version"`
	Runtime      string             `json:"runtime"`
	Features     map[string]float32 `json:"features"`
	Prediction   ForecastPrediction `json:"prediction"`
	FeatureCount int                `json:"feature_count"`
	PredictedAt  time.Time          `json:"predicted_at"`
}

// ForecastRankItem is the dashboard table row for existing predictions.
type ForecastRankItem struct {
	TSCode     string  `json:"ts_code"`
	Name       string  `json:"name"`
	Direction  int16   `json:"direction"`
	ProbUp     float32 `json:"prob_up"`
	ProbDown   float32 `json:"prob_down"`
	Confidence float32 `json:"confidence"`
}

// ForecastRankResult is returned by GET /api/v1/forecast/rank.
type ForecastRankResult struct {
	Horizon   int    `json:"horizon"`
	ModelName string `json:"model_name"`
	Version   string `json:"version"`
	// G24.4: 与 GET /forecast/:code 对齐，暴露 runtime（static / onnx），
	// 前端据此提示"当前是静态兜底模型，非真实推理"。
	Runtime string             `json:"runtime"`
	Items   []ForecastRankItem `json:"items"`
}

// ForecastService extracts deterministic market features and delegates
// inference to forecast.Engine.
type ForecastService struct {
	db     *gorm.DB
	engine *forecast.Engine
	log    *zap.Logger
}

// locAsiaShanghai is lazily resolved once at package init; we fall back
// to UTC if the local tzdata isn't available (minimal Alpine containers
// without golang.org/x/text/dateutil rely on this).
var locAsiaShanghai = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil || loc == nil {
		return time.UTC
	}
	return loc
}()

func NewForecastService(db *gorm.DB, engine *forecast.Engine, log *zap.Logger) *ForecastService {
	if db == nil {
		panic("service.ForecastService: db is required")
	}
	if engine == nil {
		panic("service.ForecastService: engine is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &ForecastService{db: db, engine: engine, log: log}
}

func (s *ForecastService) Predict(ctx context.Context, tsCode string, horizon int) (ForecastResult, error) {
	// G25.3: 用户直接输入裸 6 位代码（"688432"）也能预测，
	// 归一化后再走 validate。
	tsCode = NormalizeTsCodeInput(tsCode)
	if err := ValidateTsCode(tsCode); err != nil {
		return ForecastResult{}, err
	}
	if horizon <= 0 {
		horizon = defaultForecastHorizon
	}
	if horizon != s.engine.Horizon() {
		return ForecastResult{}, Wrap(fmt.Sprintf("Forecast:horizon:%d", horizon), ErrBadRequest)
	}
	fv, err := s.extractFeatures(ctx, tsCode)
	if err != nil {
		return ForecastResult{}, err
	}
	pred, err := s.engine.Predict(ctx, fv)
	if err != nil {
		if errors.Is(err, forecast.ErrRuntimeUnavailable) {
			return ForecastResult{}, Wrap("Forecast:runtime", ErrSourceError)
		}
		if errors.Is(err, forecast.ErrBadFeatureVector) {
			return ForecastResult{}, Wrap("Forecast:features", ErrBadRequest)
		}
		return ForecastResult{}, Wrap("Forecast:runtime", err)
	}
	return ForecastResult{
		TSCode:       tsCode,
		Horizon:      horizon,
		ModelName:    s.engine.ModelName(),
		Version:      s.engine.Version(),
		Runtime:      s.engine.RuntimeName(),
		Features:     fv.FeatureMap(),
		Prediction:   toForecastPrediction(pred),
		FeatureCount: len(fv.Values),
		PredictedAt:  time.Now(),
	}, nil
}

// RunStats is the structured summary of a single batch pass.
//
//   - Processed: count that produced a fresh row in `prediction`.
//   - Skipped:   count dropped because Predict returned a sentinel we'd
//     rather ignore for the batch path (ErrNotFound from <6 kline
//     rows, ErrBadRequest from a bad horizon).
//   - Errors:    count that errored mid-run (logged warn, didn't stop).
//   - Total:     total candidates pulled from the stock catalog.
//
// job_log.records_affected should reflect Processed; operators reading
// the JobLog row need that to be "real wins", not "we tried N things".
type RunStats struct {
	Total     int
	Processed int
	Skipped   int
	Errors    int
}

// RunOnce scans the active stock catalog and writes one prediction
// row per code. This is what jobs/forecast_batch wires into the cron
// tick — it's also reachable via a future POST /forecast/batch (not
// built in G13.4) for on-demand refreshes.
//
// Failure policy: a single stock failing does NOT stop the run; we
// count it under stats.Errors and log warn. Only an outright catalog
// read failure (db.WithContext on the stock table) returns an error,
// because in that case there is nothing useful to do and we want
// job_log to record the failure clearly.
//
// Same-day reruns replace the previous snapshot for each (ts_code,
// model_name, predict_date, horizon) tuple — see RecordOne for the
// idempotency strategy.
func (s *ForecastService) RunOnce(ctx context.Context) (RunStats, error) {
	// Metric emission: every return point calls this. We use a
	// named return + defer so the metric is emitted even if a
	// future code change adds a return in the middle of the
	// function. The `stats` and `err` named returns are the
	// data the defer reads; they shadow the function's
	// anonymous-return semantics for the caller.
	startedAt := time.Now()
	var (
		stats RunStats
		err   error
	)
	defer func() {
		// Emit on every return path, including the
		// catalog-read-failed one (stats is zero there).
		// RunStats maps 1:1 to metrics.RunBatchStats — the
		// only field not exposed as a metric is Total, which
		// is derivable as Processed+Skipped+Errors in PromQL.
		metrics.RecordForecastBatch(
			metrics.RunBatchStats{
				Processed: stats.Processed,
				Skipped:   stats.Skipped,
				Errors:    stats.Errors,
			},
			time.Since(startedAt),
		)
	}()

	var codes []string
	if derr := s.db.WithContext(ctx).
		Model(&model.Stock{}).
		Where("is_active = ?", 1).
		Order("ts_code asc").
		Pluck("ts_code", &codes).Error; derr != nil {
		err = Wrap("ForecastBatch:list-codes", ErrSourceError)
		return RunStats{}, err
	}
	stats = RunStats{Total: len(codes)}
	if len(codes) == 0 {
		s.log.Warn("forecast_batch: no active stocks in catalog")
		return stats, nil
	}
	horizon := s.engine.Horizon()
	modelName := s.engine.ModelName()
	predDate := dateInLoc(time.Now(), locAsiaShanghai)
	targetDate := predDate.AddDate(0, 0, horizon)

	s.log.Info("forecast_batch: starting",
		zap.Int("candidates", len(codes)),
		zap.String("model_name", modelName),
		zap.Int("horizon", horizon),
		zap.Time("predict_date", predDate),
	)

	for _, code := range codes {
		if rerr := s.RecordOne(ctx, code, horizon, modelName, predDate, targetDate); rerr != nil {
			switch {
			case errors.Is(rerr, ErrNotFound), errors.Is(rerr, ErrBadRequest):
				// <6 kline rows / bad horizon — drop silently for batch.
				stats.Skipped++
			default:
				stats.Errors++
				s.log.Warn("forecast_batch: record failed",
					zap.String("ts_code", code),
					zap.Error(rerr),
				)
			}
			continue
		}
		stats.Processed++
	}

	s.log.Info("forecast_batch: done",
		zap.Int("total", stats.Total),
		zap.Int("processed", stats.Processed),
		zap.Int("skipped", stats.Skipped),
		zap.Int("errors", stats.Errors),
	)
	return stats, nil
}

// RecordOne is the single-stock building block used by RunOnce.
//
// predDate / targetDate are pinned by the caller so the whole batch
// shares one (predict_date, target_date) pair — that's what keeps the
// rank query (predict_date desc, confidence desc) returning a clean
// "today's snapshot" view instead of mixed dates.
//
// Idempotency: we DELETE any existing row with the same natural key
// before INSERTing the new one. The legacy prediction table doesn't
// carry a unique index on (ts_code, model_name, predict_date, horizon),
// and adding one via AutoMigrate isn't safe on the production schema
// (it would need CREATE UNIQUE INDEX that can fail on duplicate
// historical rows). DELETE-then-INSERT gives us the same dedupe
// guarantee without DDL churn.
func (s *ForecastService) RecordOne(
	ctx context.Context,
	code string,
	horizon int,
	modelName string,
	predDate, targetDate time.Time,
) error {
	if err := ValidateTsCode(code); err != nil {
		return Wrap("Forecast:RecordOne:bad-ts-code", err)
	}
	if horizon <= 0 {
		horizon = defaultForecastHorizon
	}
	if horizon != s.engine.Horizon() {
		return Wrap(fmt.Sprintf("Forecast:RecordOne:horizon:%d", horizon), ErrBadRequest)
	}
	fv, err := s.extractFeatures(ctx, code)
	if err != nil {
		// <6 kline → ErrNotFound, bad ts_code → ErrBadRequest; bubble up
		// so RunOnce can bucket it as Skipped.
		return err
	}
	pred, err := s.engine.Predict(ctx, fv)
	if err != nil {
		if errors.Is(err, forecast.ErrBadFeatureVector) {
			return Wrap("Forecast:RecordOne:features", ErrBadRequest)
		}
		return Wrap("Forecast:RecordOne:engine", err)
	}

	featsBlob, mErr := json.Marshal(fv.FeatureMap())
	if mErr != nil {
		return Wrap("Forecast:RecordOne:features-encode", ErrSourceError)
	}

	// Idempotency: blow away today's duplicate, then insert fresh.
	delRes := s.db.WithContext(ctx).
		Where("ts_code = ? AND model_name = ? AND predict_date = ? AND horizon = ?",
			code, modelName, predDate, horizon).
		Delete(&model.Prediction{})
	if delRes.Error != nil {
		return Wrap("Forecast:RecordOne:delete-prev", delRes.Error)
	}

	direction := pred.Direction
	probUp := pred.ProbUp
	probDown := pred.ProbDown
	confidence := pred.Confidence
	row := model.Prediction{
		TSCode:      code,
		ModelName:   modelName,
		PredictDate: predDate,
		TargetDate:  targetDate,
		Horizon:     int16(horizon),
		Direction:   direction,
		ProbUp:      &probUp,
		ProbDown:    &probDown,
		Confidence:  &confidence,
		Features:    featsBlob,
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return Wrap("Forecast:RecordOne:insert", err)
	}
	return nil
}

func (s *ForecastService) Rank(ctx context.Context, horizon, limit int, modelName, version string) (ForecastRankResult, error) {
	if horizon <= 0 {
		horizon = s.engine.Horizon()
	}
	if limit <= 0 || limit > maxForecastRankLimit {
		limit = 20
	}
	if modelName == "" {
		modelName = s.engine.ModelName()
	}
	if version == "" {
		version = s.engine.Version()
	}

	var rows []model.Prediction
	if err := s.db.WithContext(ctx).
		Where("model_name = ? AND horizon = ?", modelName, horizon).
		Order("predict_date desc, confidence desc").
		Limit(limit).
		Find(&rows).Error; err != nil {
		return ForecastRankResult{}, Wrap("ForecastRank", err)
	}
	// G24.4: prediction 行里没有股票名，此前 rank 直接把 ts_code 填进
	// name，前端名称列显示的永远是代码。两段查询补名（避免跨表 JOIN）；
	// stock 表查不到的代码回退 ts_code，行不丢。
	names := s.stockNames(ctx, tsCodesOf(rows))
	items := make([]ForecastRankItem, 0, len(rows))
	for _, row := range rows {
		name := names[row.TSCode]
		if name == "" {
			name = row.TSCode
		}
		items = append(items, ForecastRankItem{
			TSCode:     row.TSCode,
			Name:       name,
			Direction:  row.Direction,
			ProbUp:     float32Value(row.ProbUp),
			ProbDown:   float32Value(row.ProbDown),
			Confidence: float32Value(row.Confidence),
		})
	}
	return ForecastRankResult{Horizon: horizon, ModelName: modelName, Version: version, Runtime: s.engine.RuntimeName(), Items: items}, nil
}

func tsCodesOf(rows []model.Prediction) []string {
	codes := make([]string, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, r := range rows {
		if _, ok := seen[r.TSCode]; ok {
			continue
		}
		seen[r.TSCode] = struct{}{}
		codes = append(codes, r.TSCode)
	}
	return codes
}

// stockNames maps ts_code → A 股简称 for the given codes. Missing
// codes are simply absent from the map; caller falls back to ts_code.
func (s *ForecastService) stockNames(ctx context.Context, codes []string) map[string]string {
	out := make(map[string]string, len(codes))
	if len(codes) == 0 {
		return out
	}
	var rows []model.Stock
	if err := s.db.WithContext(ctx).
		Select("ts_code", "name").
		Where("ts_code IN ?", codes).
		Find(&rows).Error; err != nil {
		// 名称只是展示增强，查询失败不拖垮 rank 本身
		return out
	}
	for _, r := range rows {
		out[r.TSCode] = r.Name
	}
	return out
}

func (s *ForecastService) extractFeatures(ctx context.Context, tsCode string) (forecast.FeatureVector, error) {
	featureNames := s.engine.FeatureNames()
	if len(featureNames) == 0 {
		featureNames = defaultFeatureNames()
	}
	var rows []model.KlineDaily
	if err := s.db.WithContext(ctx).
		Where("ts_code = ?", tsCode).
		Order("trade_date desc").
		Limit(20).
		Find(&rows).Error; err != nil {
		return forecast.FeatureVector{}, Wrap("ForecastFeatures", err)
	}
	if len(rows) < 6 {
		return forecast.FeatureVector{}, Wrap("ForecastFeatures:not-enough-kline", ErrNotFound)
	}
	features := buildFeatureMap(rows)
	values := make([]float32, 0, len(featureNames))
	for _, name := range featureNames {
		values = append(values, features[name])
	}
	return forecast.FeatureVector{Names: featureNames, Values: values}, nil
}

func defaultFeatureNames() []string {
	return []string{"return_1d", "return_5d", "ma5_gap", "ma20_gap", "vol_ratio_5d", "turnover_rate"}
}

func buildFeatureMap(desc []model.KlineDaily) map[string]float32 {
	latest := desc[0]
	close0 := decimalFloat(latest.Close)
	close1 := decimalFloat(desc[1].Close)
	close5 := decimalFloat(desc[5].Close)
	ma5 := averageClose(desc, 5)
	ma20 := averageClose(desc, minInt(20, len(desc)))
	vol0 := decimalFloat(latest.Vol)
	vol5 := averageVol(desc, minInt(5, len(desc)))
	return map[string]float32{
		"return_1d":     pct(close0, close1),
		"return_5d":     pct(close0, close5),
		"ma5_gap":       pct(close0, ma5),
		"ma20_gap":      pct(close0, ma20),
		"vol_ratio_5d":  ratio(vol0, vol5),
		"turnover_rate": decimalFloat(latest.TurnoverRate),
	}
}

func averageClose(rows []model.KlineDaily, n int) float32 {
	var sum float32
	for i := 0; i < n; i++ {
		sum += decimalFloat(rows[i].Close)
	}
	return sum / float32(n)
}

func averageVol(rows []model.KlineDaily, n int) float32 {
	var sum float32
	for i := 0; i < n; i++ {
		sum += decimalFloat(rows[i].Vol)
	}
	return sum / float32(n)
}

func decimalFloat(v decimal.NullDecimal) float32 {
	if !v.Valid {
		return 0
	}
	f, _ := v.Decimal.Float64()
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return float32(f)
}

func pct(cur, base float32) float32 {
	if base == 0 {
		return 0
	}
	return (cur - base) / base
}

func ratio(cur, base float32) float32 {
	if base == 0 {
		return 0
	}
	return cur / base
}

func float32Value(v *float32) float32 {
	if v == nil {
		return 0
	}
	return *v
}

func toForecastPrediction(pred forecast.Prediction) ForecastPrediction {
	return ForecastPrediction{
		Direction:  pred.Direction,
		ProbUp:     pred.ProbUp,
		ProbDown:   pred.ProbDown,
		Confidence: pred.Confidence,
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// dateInLoc returns t's date component expressed as a UTC-midnight
// time.Time in the requested location. We store DATE-only columns with
// the time-of-day zeroed so equality checks in queries stay trivially
// correct regardless of which tz produced the value.
func dateInLoc(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	local := t.In(loc)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, loc)
}
