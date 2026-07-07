package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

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
	TSCode       string               `json:"ts_code"`
	Horizon      int                  `json:"horizon"`
	ModelName    string               `json:"model_name"`
	Version      string               `json:"version"`
	Runtime      string               `json:"runtime"`
	Features     map[string]float32   `json:"features"`
	Prediction   ForecastPrediction   `json:"prediction"`
	FeatureCount int                  `json:"feature_count"`
	PredictedAt  time.Time            `json:"predicted_at"`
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
	Horizon   int                `json:"horizon"`
	ModelName string             `json:"model_name"`
	Version   string             `json:"version"`
	Items     []ForecastRankItem `json:"items"`
}

// ForecastService extracts deterministic market features and delegates
// inference to forecast.Engine.
type ForecastService struct {
	db     *gorm.DB
	engine *forecast.Engine
	log    *zap.Logger
}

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
	items := make([]ForecastRankItem, 0, len(rows))
	for _, row := range rows {
		items = append(items, ForecastRankItem{
			TSCode:     row.TSCode,
			Name:       row.TSCode,
			Direction:  row.Direction,
			ProbUp:     float32Value(row.ProbUp),
			ProbDown:   float32Value(row.ProbDown),
			Confidence: float32Value(row.Confidence),
		})
	}
	return ForecastRankResult{Horizon: horizon, ModelName: modelName, Version: version, Items: items}, nil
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
		"return_1d":    pct(close0, close1),
		"return_5d":    pct(close0, close5),
		"ma5_gap":      pct(close0, ma5),
		"ma20_gap":     pct(close0, ma20),
		"vol_ratio_5d": ratio(vol0, vol5),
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
