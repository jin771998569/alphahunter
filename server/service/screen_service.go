package service

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
)

type SelectionFilterConfig struct {
	MinListingDays  int
	MinAmount20D    float64
	MinTurnoverRate float64
	MaxTurnoverRate float64
}

func DefaultSelectionFilterConfig() SelectionFilterConfig {
	return SelectionFilterConfig{
		MinListingDays: 60, MinAmount20D: 5_000_000,
		MinTurnoverRate: 0.1, MaxTurnoverRate: 30,
	}
}

type StockScreenInput struct {
	TSCode           string
	Name             string
	ListedAt         time.Time
	AsOf             time.Time
	AvgAmount20D     float64
	TurnoverRate     float64
	FinancialRedFlag bool
}

func ApplyStockFilter(stock StockScreenInput, cfg SelectionFilterConfig) (bool, string) {
	name := strings.ToUpper(strings.TrimSpace(stock.Name))
	if strings.Contains(name, "ST") || strings.Contains(name, "*ST") {
		return false, "st"
	}
	referenceDate := time.Now()
	if !stock.AsOf.IsZero() {
		referenceDate = stock.AsOf
	}
	if !stock.ListedAt.IsZero() && referenceDate.Sub(stock.ListedAt) < time.Duration(cfg.MinListingDays)*24*time.Hour {
		return false, "new_listing"
	}
	if stock.AvgAmount20D < cfg.MinAmount20D {
		return false, "low_amount_20d"
	}
	if stock.TurnoverRate < cfg.MinTurnoverRate || stock.TurnoverRate > cfg.MaxTurnoverRate {
		return false, "turnover_out_of_range"
	}
	if stock.FinancialRedFlag {
		return false, "financial_red_flag"
	}
	return true, ""
}

type StockFactorWeights struct {
	Trend            float64
	RelativeStrength float64
	Chip             float64
	Capital          float64
	Fund             float64
}

func DefaultStockFactorWeights() StockFactorWeights {
	return StockFactorWeights{Trend: 0.35, RelativeStrength: 0.20, Chip: 0.15, Capital: 0.15, Fund: 0.15}
}

type StockFactorInput struct {
	Trend            float64
	RelativeStrength float64
	Chip             float64
	Capital          float64
	Fund             float64
	ChaseHigh        float64
}

func ScoreStockFactors(input StockFactorInput, weights StockFactorWeights) float64 {
	positiveWeight := weights.Trend + weights.RelativeStrength + weights.Chip + weights.Capital + weights.Fund
	if positiveWeight <= 0 {
		return 0
	}
	score := (input.Trend*weights.Trend + input.RelativeStrength*weights.RelativeStrength +
		input.Chip*weights.Chip + input.Capital*weights.Capital + input.Fund*weights.Fund) / positiveWeight
	return clampFloat(score-0.25*input.ChaseHigh, 0, 100)
}

type ScreenService struct {
	db            *gorm.DB
	filter        SelectionFilterConfig
	factorWeights StockFactorWeights
	candidatesMax int
	topIndustries int
	log           *zap.Logger
}

func NewScreenService(db *gorm.DB, filter SelectionFilterConfig, factorWeights StockFactorWeights, candidatesMax, topIndustries int, log *zap.Logger) *ScreenService {
	if log == nil {
		log = zap.NewNop()
	}
	if filter == (SelectionFilterConfig{}) {
		filter = DefaultSelectionFilterConfig()
	}
	if factorWeights == (StockFactorWeights{}) {
		factorWeights = DefaultStockFactorWeights()
	}
	if candidatesMax <= 0 {
		candidatesMax = 50
	}
	if topIndustries <= 0 {
		topIndustries = 10
	}
	return &ScreenService{db: db, filter: filter, factorWeights: factorWeights, candidatesMax: candidatesMax, topIndustries: topIndustries, log: log}
}

func (s *ScreenService) Run(ctx context.Context, runDate time.Time, profile string) (model.ScreenRun, error) {
	if s == nil || s.db == nil {
		return model.ScreenRun{}, fmt.Errorf("screen service: nil database")
	}
	if runDate.IsZero() {
		return model.ScreenRun{}, fmt.Errorf("screen service: zero run date")
	}
	if strings.TrimSpace(profile) == "" {
		profile = "swing"
	}
	date := normalizeDate(runDate)
	var run model.ScreenRun
	dateStart := date.Format("2006-01-02")
	dateEnd := date.AddDate(0, 0, 1).Format("2006-01-02")
	err := s.db.WithContext(ctx).Where("run_date >= ? AND run_date < ? AND profile = ?", dateStart, dateEnd, profile).First(&run).Error
	if err == nil && run.Status == "done" {
		return run, nil
	}
	if err != nil && err != gorm.ErrRecordNotFound {
		return model.ScreenRun{}, fmt.Errorf("screen service: load run: %w", err)
	}
	if run.ID == 0 {
		run = model.ScreenRun{RunDate: date, Profile: profile, Status: "running"}
		if err := s.db.WithContext(ctx).Create(&run).Error; err != nil {
			return model.ScreenRun{}, fmt.Errorf("screen service: create run: %w", err)
		}
	} else {
		run.Status, run.Error = "running", ""
		if err := s.db.WithContext(ctx).Save(&run).Error; err != nil {
			return model.ScreenRun{}, fmt.Errorf("screen service: restart run: %w", err)
		}
		_ = s.db.WithContext(ctx).Where("run_id = ?", run.ID).Delete(&model.ScreenResult{}).Error
	}

	results, warnings, topIndustries, universe, err := s.buildResults(ctx, date)
	if err != nil {
		run.Status, run.Error = "failed", err.Error()
		warningBytes, _ := json.Marshal(warnings)
		run.Warnings = warningBytes
		_ = s.db.WithContext(ctx).Save(&run).Error
		return run, err
	}
	run.UniverseCount = universe
	run.FilterPassedCount = len(results)
	run.Status = "done"
	run.Error = ""
	run.TopIndustries, _ = json.Marshal(topIndustries)
	run.Warnings, _ = json.Marshal(warnings)
	if err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if len(results) > 0 {
			for i := range results {
				results[i].RunID = run.ID
				results[i].RunDate = date
			}
			if err := tx.CreateInBatches(&results, 200).Error; err != nil {
				return err
			}
		}
		return tx.Save(&run).Error
	}); err != nil {
		return run, fmt.Errorf("screen service: persist run: %w", err)
	}
	return run, nil
}

func (s *ScreenService) ListRuns(ctx context.Context, date time.Time) ([]model.ScreenRun, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("screen service: nil database")
	}
	start := normalizeDate(date).Format("2006-01-02")
	end := normalizeDate(date).AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.ScreenRun
	err := s.db.WithContext(ctx).Where("run_date >= ? AND run_date < ?", start, end).Order("profile asc, id desc").Find(&rows).Error
	return rows, err
}

func (s *ScreenService) GetRun(ctx context.Context, id uint64) (model.ScreenRun, error) {
	if s == nil || s.db == nil {
		return model.ScreenRun{}, fmt.Errorf("screen service: nil database")
	}
	var row model.ScreenRun
	if err := s.db.WithContext(ctx).First(&row, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return model.ScreenRun{}, ErrNotFound
		}
		return model.ScreenRun{}, err
	}
	return row, nil
}

func (s *ScreenService) ListResults(ctx context.Context, runID uint64) ([]model.ScreenResult, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("screen service: nil database")
	}
	var rows []model.ScreenResult
	err := s.db.WithContext(ctx).Where("run_id = ?", runID).Order("rank_in_run asc, ts_code asc").Limit(200).Find(&rows).Error
	return rows, err
}

func (s *ScreenService) ListIndustries(ctx context.Context, date time.Time) ([]model.IndustrySnapshot, error) {
	if s == nil || s.db == nil {
		return nil, fmt.Errorf("screen service: nil database")
	}
	start := normalizeDate(date).Format("2006-01-02")
	end := normalizeDate(date).AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.IndustrySnapshot
	err := s.db.WithContext(ctx).Where("snapshot_date >= ? AND snapshot_date < ?", start, end).Order("strength_score desc, industry_code asc").Limit(100).Find(&rows).Error
	return rows, err
}

type screenCandidate struct {
	model.ScreenResult
	name       string
	rawFactors StockFactorInput
}

func (s *ScreenService) buildResults(ctx context.Context, date time.Time) ([]model.ScreenResult, []string, []string, int, error) {
	var stocks []model.Stock
	if err := s.db.WithContext(ctx).Where("is_active = ?", 1).Find(&stocks).Error; err != nil {
		return nil, nil, nil, 0, fmt.Errorf("screen service: load stocks: %w", err)
	}
	if len(stocks) == 0 {
		return nil, nil, nil, 0, fmt.Errorf("screen service: no active stocks")
	}
	for _, stock := range stocks {
		if !stock.IndustryCode.Valid || strings.TrimSpace(stock.IndustryCode.String) == "" {
			return nil, []string{"industry_code_missing"}, nil, len(stocks), fmt.Errorf("screen service: stock %s missing industry code", stock.TSCode)
		}
	}

	allowedIndustries, topIndustries, warnings := s.allowedIndustries(ctx, date)
	var klines []model.KlineDaily
	if err := s.db.WithContext(ctx).Where("trade_date <= ? AND trade_date >= ?", date.Format("2006-01-02"), date.AddDate(0, 0, -30).Format("2006-01-02")).Order("ts_code asc, trade_date asc").Find(&klines).Error; err != nil {
		return nil, warnings, topIndustries, len(stocks), fmt.Errorf("screen service: load klines: %w", err)
	}
	byCode := make(map[string][]model.KlineDaily)
	for _, row := range klines {
		byCode[row.TSCode] = append(byCode[row.TSCode], row)
	}
	var topRows []model.TopList
	if err := s.db.WithContext(ctx).Where("trade_date = ?", date.Format("2006-01-02")).Find(&topRows).Error; err != nil {
		warnings = append(warnings, "capital_missing")
	}
	capitalByCode := make(map[string]float64)
	for _, row := range topRows {
		if row.NetAmount.Valid {
			capitalByCode[row.TSCode] += row.NetAmount.Decimal.InexactFloat64()
		}
	}
	var financials []model.FinancialIndicator
	if err := s.db.WithContext(ctx).Where("report_date <= ?", date.Format("2006-01-02")).Find(&financials).Error; err != nil {
		warnings = append(warnings, "fund_missing")
	}
	fundByCode := make(map[string]float64)
	for _, row := range financials {
		if row.ROE.Valid {
			fundByCode[row.TSCode] = row.ROE.Decimal.InexactFloat64()
		}
	}
	var chips []model.ChipDistributionResult
	if err := s.db.WithContext(ctx).Where("as_of <= ?", date.Format("2006-01-02")).Find(&chips).Error; err != nil {
		warnings = append(warnings, "chip_missing")
	}
	chipByCode := make(map[string]float64)
	for _, row := range chips {
		if row.ProfitRatio.Valid {
			chipByCode[row.TSCode] = row.ProfitRatio.Decimal.InexactFloat64() * 100
		}
	}

	candidates := make([]screenCandidate, 0, len(stocks))
	for _, stock := range stocks {
		if _, ok := allowedIndustries[stock.IndustryCode.String]; !ok {
			continue
		}
		rows := byCode[stock.TSCode]
		metric := buildStockMetric(rows, capitalByCode[stock.TSCode], fundByCode[stock.TSCode], chipByCode[stock.TSCode])
		financialRedFlag := false
		if value, ok := fundByCode[stock.TSCode]; ok && value < -30 {
			financialRedFlag = true
		}
		ok, reason := ApplyStockFilter(StockScreenInput{TSCode: stock.TSCode, Name: stock.Name, ListedAt: nullTimeValue(stock.ListDate), AsOf: date, AvgAmount20D: metric.amount20, TurnoverRate: metric.turnover, FinancialRedFlag: financialRedFlag}, s.filter)
		if !ok {
			warnings = append(warnings, "filtered:"+reason)
			continue
		}
		candidates = append(candidates, screenCandidate{ScreenResult: model.ScreenResult{TSCode: stock.TSCode, IndustryCode: stock.IndustryCode.String}, name: stock.Name, rawFactors: metric.factors})
	}
	if len(candidates) == 0 {
		return nil, uniqueStrings(warnings), topIndustries, len(stocks), nil
	}
	normalizeCandidateFactors(candidates)
	for i := range candidates {
		factors := map[string]float64{
			"trend": candidates[i].rawFactors.Trend, "relative_strength": candidates[i].rawFactors.RelativeStrength,
			"chip": candidates[i].rawFactors.Chip, "capital": candidates[i].rawFactors.Capital,
			"fund": candidates[i].rawFactors.Fund, "chase_high": candidates[i].rawFactors.ChaseHigh,
		}
		score := ScoreStockFactors(candidates[i].rawFactors, s.factorWeights)
		candidates[i].CompositeScore = score
		candidates[i].FactorScores, _ = json.Marshal(factors)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].CompositeScore == candidates[j].CompositeScore {
			return candidates[i].TSCode < candidates[j].TSCode
		}
		return candidates[i].CompositeScore > candidates[j].CompositeScore
	})
	if len(candidates) > s.candidatesMax {
		candidates = candidates[:s.candidatesMax]
	}
	results := make([]model.ScreenResult, len(candidates))
	for i := range candidates {
		results[i] = candidates[i].ScreenResult
		results[i].RankInRun = i + 1
		results[i].EnteredAI = 1
	}
	return results, uniqueStrings(warnings), topIndustries, len(stocks), nil
}

type stockMetric struct {
	amount20 float64
	turnover float64
	factors  StockFactorInput
}

func buildStockMetric(rows []model.KlineDaily, capital, fund, chip float64) stockMetric {
	metric := stockMetric{factors: StockFactorInput{Capital: capital, Fund: fund, Chip: chip}}
	if metric.factors.Capital == 0 {
		metric.factors.Capital = 50
	}
	if metric.factors.Fund == 0 {
		metric.factors.Fund = 50
	}
	if metric.factors.Chip == 0 {
		metric.factors.Chip = 50
	}
	if len(rows) == 0 {
		return metric
	}
	limit := len(rows)
	if limit > 20 {
		limit = 20
	}
	for _, row := range rows[len(rows)-limit:] {
		if row.Amount.Valid {
			metric.amount20 += row.Amount.Decimal.InexactFloat64()
		}
		if row.TurnoverRate.Valid {
			metric.turnover += row.TurnoverRate.Decimal.InexactFloat64()
		}
	}
	metric.amount20 /= float64(limit)
	metric.turnover /= float64(limit)
	latest := rows[len(rows)-1]
	if latest.ChangePct.Valid {
		metric.factors.Trend = latest.ChangePct.Decimal.InexactFloat64()
		metric.factors.RelativeStrength = metric.factors.Trend
		if metric.factors.Trend > 8 {
			metric.factors.ChaseHigh = 100
		}
	}
	return metric
}

func (s *ScreenService) allowedIndustries(ctx context.Context, date time.Time) (map[string]struct{}, []string, []string) {
	var snapshots []model.IndustrySnapshot
	warnings := []string{}
	query := s.db.WithContext(ctx).Where("snapshot_date = ?", date.Format("2006-01-02")).Order("strength_score desc, industry_code asc").Limit(s.topIndustries).Find(&snapshots)
	if query.Error != nil {
		warnings = append(warnings, "industry_snapshot_missing")
		return nil, nil, warnings
	}
	allowed := make(map[string]struct{}, len(snapshots))
	top := make([]string, 0, len(snapshots))
	for _, row := range snapshots {
		allowed[row.IndustryCode] = struct{}{}
		top = append(top, row.IndustryCode)
	}
	if len(allowed) == 0 {
		warnings = append(warnings, "industry_snapshot_missing")
		return allIndustryCodes(ctx, s.db), top, warnings
	}
	return allowed, top, warnings
}

func allIndustryCodes(ctx context.Context, db *gorm.DB) map[string]struct{} {
	var rows []model.Stock
	_ = db.WithContext(ctx).Where("is_active = ?", 1).Select("industry_code").Find(&rows).Error
	out := make(map[string]struct{})
	for _, row := range rows {
		if row.IndustryCode.Valid {
			out[row.IndustryCode.String] = struct{}{}
		}
	}
	return out
}

func normalizeCandidateFactors(candidates []screenCandidate) {
	values := [][]float64{make([]float64, len(candidates)), make([]float64, len(candidates)), make([]float64, len(candidates)), make([]float64, len(candidates)), make([]float64, len(candidates)), make([]float64, len(candidates))}
	for i := range candidates {
		f := candidates[i].rawFactors
		values[0][i], values[1][i], values[2][i] = f.Trend, f.RelativeStrength, f.Chip
		values[3][i], values[4][i], values[5][i] = f.Capital, f.Fund, f.ChaseHigh
	}
	for i := range candidates {
		candidates[i].rawFactors.Trend = RobustNormalize(values[0])[i]
		candidates[i].rawFactors.RelativeStrength = RobustNormalize(values[1])[i]
		candidates[i].rawFactors.Chip = RobustNormalize(values[2])[i]
		candidates[i].rawFactors.Capital = RobustNormalize(values[3])[i]
		candidates[i].rawFactors.Fund = RobustNormalize(values[4])[i]
		candidates[i].rawFactors.ChaseHigh = RobustNormalize(values[5])[i]
	}
}

func nullTimeValue(value sql.NullTime) time.Time {
	if value.Valid {
		return value.Time
	}
	return time.Time{}
}

func normalizeDate(value time.Time) time.Time {
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if _, ok := seen[value]; ok || value == "" {
			continue
		}
		seen[value] = struct{}{}
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func clampFloat(value, low, high float64) float64 {
	if math.IsNaN(value) || math.IsInf(value, 0) {
		return low
	}
	if value < low {
		return low
	}
	if value > high {
		return high
	}
	return value
}
