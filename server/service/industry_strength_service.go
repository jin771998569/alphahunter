package service

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
)

// IndustryStrengthInput contains already-normalized 0..100 dimensions.
// A nil dimension is excluded and its configured weight is redistributed
// proportionally across the dimensions that are present.
type IndustryStrengthInput struct {
	Momentum   *float64
	ThemeHeat  *float64
	Capital    *float64
	Sentiment  *float64
	Prosperity *float64
	Crowding   *float64
}

type IndustryStrengthWeights struct {
	Momentum   float64
	ThemeHeat  float64
	Capital    float64
	Sentiment  float64
	Prosperity float64
	Crowding   float64
}

type IndustryStrengthResult struct {
	Score    float64
	Values   map[string]float64
	Warnings []string
}

func DefaultIndustryStrengthWeights() IndustryStrengthWeights {
	return IndustryStrengthWeights{
		Momentum: 0.35, ThemeHeat: 0.20, Capital: 0.15,
		Sentiment: 0.10, Prosperity: 0.20, Crowding: 0.15,
	}
}

func ScoreIndustryStrength(input IndustryStrengthInput, weights IndustryStrengthWeights) IndustryStrengthResult {
	type dimension struct {
		name   string
		value  *float64
		weight float64
		negate bool
	}
	dimensions := []dimension{
		{"momentum", input.Momentum, weights.Momentum, false},
		{"theme_heat", input.ThemeHeat, weights.ThemeHeat, false},
		{"capital", input.Capital, weights.Capital, false},
		{"sentiment", input.Sentiment, weights.Sentiment, false},
		{"prosperity", input.Prosperity, weights.Prosperity, false},
		{"crowding", input.Crowding, weights.Crowding, true},
	}
	result := IndustryStrengthResult{Values: make(map[string]float64, len(dimensions))}
	activeWeight := 0.0
	weighted := 0.0
	for _, dim := range dimensions {
		if dim.value == nil || dim.weight <= 0 {
			if dim.value == nil {
				result.Warnings = append(result.Warnings, dim.name+"_missing")
			}
			continue
		}
		value := clamp(*dim.value, 0, 100)
		result.Values[dim.name] = value
		activeWeight += dim.weight
		if dim.negate {
			weighted -= value * dim.weight
		} else {
			weighted += value * dim.weight
		}
	}
	if activeWeight > 0 {
		result.Score = clamp(weighted/activeWeight, 0, 100)
	}
	sort.Strings(result.Warnings)
	return result
}

func clamp(v, minValue, maxValue float64) float64 {
	if v < minValue {
		return minValue
	}
	if v > maxValue {
		return maxValue
	}
	return v
}

// RobustNormalize converts a cross-section to 0..100 using median/MAD.
// It is deterministic and does not leak future rows into a historical run.
func RobustNormalize(values []float64) []float64 {
	if len(values) == 0 {
		return nil
	}
	medianValue := median(values)
	deviations := make([]float64, len(values))
	for i, value := range values {
		deviations[i] = math.Abs(value - medianValue)
	}
	mad := median(deviations)
	if mad < 1e-9 {
		out := make([]float64, len(values))
		for i := range out {
			out[i] = 50
		}
		return out
	}
	out := make([]float64, len(values))
	for i, value := range values {
		// 1.4826 scales MAD to a standard-deviation-like value.
		z := (value - medianValue) / (1.4826 * mad)
		out[i] = clamp(50+16.6667*z, 0, 100)
	}
	return out
}

func median(values []float64) float64 {
	copyValues := append([]float64(nil), values...)
	sort.Float64s(copyValues)
	middle := len(copyValues) / 2
	if len(copyValues)%2 == 1 {
		return copyValues[middle]
	}
	return (copyValues[middle-1] + copyValues[middle]) / 2
}

type IndustryStrengthService struct {
	db      *gorm.DB
	weights IndustryStrengthWeights
	log     *zap.Logger
}

func NewIndustryStrengthService(db *gorm.DB, weights IndustryStrengthWeights, log *zap.Logger) *IndustryStrengthService {
	if log == nil {
		log = zap.NewNop()
	}
	if weights == (IndustryStrengthWeights{}) {
		weights = DefaultIndustryStrengthWeights()
	}
	return &IndustryStrengthService{db: db, weights: weights, log: log}
}

// BuildSnapshots persists the supplied aggregates. The job owns data loading;
// keeping persistence here makes the calculation easy to test independently.
func (s *IndustryStrengthService) BuildSnapshots(ctx context.Context, runDate time.Time, aggregates []IndustryAggregate) (int, error) {
	if s == nil || s.db == nil {
		return 0, fmt.Errorf("industry strength service: nil database")
	}
	if runDate.IsZero() {
		return 0, fmt.Errorf("industry strength service: zero run date")
	}
	date := time.Date(runDate.Year(), runDate.Month(), runDate.Day(), 0, 0, 0, 0, time.UTC)
	rows := make([]model.IndustrySnapshot, 0, len(aggregates))
	for _, aggregate := range aggregates {
		if strings.TrimSpace(aggregate.IndustryCode) == "" {
			continue
		}
		result := ScoreIndustryStrength(aggregate.Input, s.weights)

		warnings, _ := json.Marshal(result.Warnings)
		extra, _ := json.Marshal(map[string]any{
			"industry_name": aggregate.IndustryName,
			"member_count":  aggregate.MemberCount,
			"drivers":       aggregate.Drivers,
		})
		rows = append(rows, model.IndustrySnapshot{
			IndustryCode:  aggregate.IndustryCode,
			SnapshotDate:  date,
			PEAvg:         float32Ptr(aggregate.PEAvg),
			PBAvg:         float32Ptr(aggregate.PBAvg),
			ChangePct1D:   float32Ptr(aggregate.ChangePct1D),
			ChangePct5D:   float32Ptr(aggregate.ChangePct5D),
			ChangePct20D:  float32Ptr(aggregate.ChangePct20D),
			NetInflow:     float32Ptr(aggregate.NetInflow),
			ThemeHeat:     float32PtrOrNil(aggregate.Input.ThemeHeat),
			Sentiment:     float32PtrOrNil(aggregate.Input.Sentiment),
			Prosperity:    float32PtrOrNil(aggregate.Input.Prosperity),
			Crowding:      float32PtrOrNil(aggregate.Input.Crowding),
			StrengthScore: float32(result.Score),
			Warnings:      warnings,
			Extra:         extra,
		})
	}
	if len(rows) == 0 {
		return 0, fmt.Errorf("industry strength service: no industry aggregates")
	}
	result := s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "industry_code"}, {Name: "snapshot_date"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"pe_avg", "pb_avg", "change_pct_1d", "change_pct_5d", "change_pct_20d",
			"net_inflow", "theme_heat", "sentiment", "prosperity", "crowding",
			"strength_score", "warnings", "extra",
		}),
	}).CreateInBatches(rows, 200)
	return int(result.RowsAffected), result.Error
}

type IndustryAggregate struct {
	IndustryCode string
	IndustryName string
	MemberCount  int
	Input        IndustryStrengthInput
	PEAvg        float64
	PBAvg        float64
	ChangePct1D  float64
	ChangePct5D  float64
	ChangePct20D float64
	NetInflow    float64
	Drivers      []string
}

func float32Ptr(v float64) *float32 {
	x := float32(v)
	return &x
}

func float32PtrOrNil(v *float64) *float32 {
	if v == nil {
		return nil
	}
	return float32Ptr(*v)
}
