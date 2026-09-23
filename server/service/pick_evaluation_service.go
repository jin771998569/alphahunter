package service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
)

var evaluationHorizons = []int{1, 5, 20}

type PickEvaluationService struct {
	db            *gorm.DB
	benchmarkCode string
	log           *zap.Logger
}

func NewPickEvaluationService(db *gorm.DB, benchmarkCode string, log *zap.Logger) *PickEvaluationService {
	if log == nil {
		log = zap.NewNop()
	}
	if strings.TrimSpace(benchmarkCode) == "" {
		benchmarkCode = "000300.SH"
	}
	return &PickEvaluationService{db: db, benchmarkCode: benchmarkCode, log: log}
}

// EvaluatePick returns available=true only when both stock and benchmark
// prices exist. The evaluation close is the first available trading-day close
// on or after pick_date+horizon.
func (s *PickEvaluationService) EvaluatePick(ctx context.Context, pick model.AIPick, horizon int) (evaluation model.PickEvaluation, available bool, err error) {
	if s == nil || s.db == nil {
		return evaluation, false, fmt.Errorf("pick evaluation service: nil database")
	}
	if !containsInt(evaluationHorizons, horizon) {
		return evaluation, false, fmt.Errorf("pick evaluation service: unsupported horizon %d", horizon)
	}
	entry, err := s.firstClose(ctx, pick.TSCode, pick.PickDate, pick.PickDate.AddDate(0, 0, 1))
	if err != nil {
		return evaluation, false, err
	}
	if entry.Close == 0 {
		return evaluation, false, nil
	}
	target := normalizeDate(pick.PickDate).AddDate(0, 0, horizon)
	eval, err := s.firstClose(ctx, pick.TSCode, target, target.AddDate(0, 0, 10))
	if err != nil {
		return evaluation, false, err
	}
	if eval.Close == 0 {
		return evaluation, false, nil
	}
	benchmarkEntry, err := s.firstClose(ctx, s.benchmarkCode, pick.PickDate, pick.PickDate.AddDate(0, 0, 1))
	if err != nil {
		return evaluation, false, err
	}
	if benchmarkEntry.Close == 0 {
		return evaluation, false, nil
	}
	benchmarkEval, err := s.firstClose(ctx, s.benchmarkCode, eval.Date, eval.Date)
	if err != nil {
		return evaluation, false, err
	}
	if benchmarkEval.Close == 0 {
		return evaluation, false, nil
	}
	actualReturn := eval.Close/entry.Close - 1
	benchmarkReturn := benchmarkEval.Close/benchmarkEntry.Close - 1
	return model.PickEvaluation{
		PickID: pick.ID, TSCode: pick.TSCode, Horizon: horizon,
		EntryDate: entry.Date, EvalDate: eval.Date,
		EntryClose: entry.Close, EvalClose: eval.Close,
		ActualReturn: actualReturn, BenchmarkReturn: benchmarkReturn,
		ExcessReturn: actualReturn - benchmarkReturn, EvaluatedAt: time.Now(),
	}, true, nil
}

type pricePoint struct {
	Date  time.Time
	Close float64
}

func (s *PickEvaluationService) firstClose(ctx context.Context, tsCode string, start, end time.Time) (pricePoint, error) {
	var row model.KlineDaily
	query := s.db.WithContext(ctx).Where("ts_code = ? AND trade_date >= ? AND trade_date < ? AND close IS NOT NULL", tsCode, normalizeDate(start).Format("2006-01-02"), normalizeDate(end).AddDate(0, 0, 1).Format("2006-01-02")).Order("trade_date asc").First(&row)
	if query.Error != nil {
		if query.Error == gorm.ErrRecordNotFound {
			return pricePoint{}, nil
		}
		return pricePoint{}, query.Error
	}
	if !row.Close.Valid || row.Close.Decimal.IsZero() {
		return pricePoint{}, nil
	}
	return pricePoint{Date: normalizeDate(row.TradeDate), Close: row.Close.Decimal.InexactFloat64()}, nil
}

func (s *PickEvaluationService) Backfill(ctx context.Context, asOf time.Time) (int, []string, error) {
	var picks []model.AIPick
	if err := s.db.WithContext(ctx).Where("pick_date <= ?", normalizeDate(asOf).Format("2006-01-02")).Find(&picks).Error; err != nil {
		return 0, nil, err
	}
	warnings := make([]string, 0)
	created := 0
	for _, pick := range picks {
		for _, horizon := range evaluationHorizons {
			row, available, err := s.EvaluatePick(ctx, pick, horizon)
			if err != nil {
				return created, warnings, err
			}
			if !available {
				warnings = append(warnings, fmt.Sprintf("%s:t+%d:price_unavailable", pick.TSCode, horizon))
				continue
			}
			result := s.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&row)
			if result.Error != nil {
				return created, warnings, result.Error
			}
			created += int(result.RowsAffected)
		}
	}
	sort.Strings(warnings)
	return created, warnings, nil
}

type EvaluationMetrics struct {
	SampleCount     int
	WinRate         float64
	AverageExcess   float64
	MedianExcess    float64
	MaxAdverseProxy float64
}

func AggregateEvaluationMetrics(rows []model.PickEvaluation) EvaluationMetrics {
	metrics := EvaluationMetrics{SampleCount: len(rows)}
	if len(rows) == 0 {
		return metrics
	}
	values := make([]float64, len(rows))
	for i, row := range rows {
		values[i] = row.ExcessReturn
		metrics.AverageExcess += row.ExcessReturn
		if row.ExcessReturn > 0 {
			metrics.WinRate++
		}
		if row.ExcessReturn < metrics.MaxAdverseProxy {
			metrics.MaxAdverseProxy = row.ExcessReturn
		}
	}
	metrics.AverageExcess /= float64(len(rows))
	metrics.WinRate /= float64(len(rows))
	sort.Float64s(values)
	middle := len(values) / 2
	if len(values)%2 == 1 {
		metrics.MedianExcess = values[middle]
	} else {
		metrics.MedianExcess = (values[middle-1] + values[middle]) / 2
	}
	return metrics
}

func containsInt(values []int, want int) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
