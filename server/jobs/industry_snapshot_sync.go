package jobs

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
)

const industryCoverageGate = 0.90

// IndustrySnapshotSync aggregates the persisted market evidence available
// before today's close and writes one snapshot per industry. Optional tables
// degrade to nil dimensions; stock classification and daily kline data are
// required for a useful industry snapshot.
func IndustrySnapshotSync(svc *service.IndustryStrengthService, db *gorm.DB, log *zap.Logger) func() (int, error) {
	if log == nil {
		log = zap.NewNop()
	}
	return func() (int, error) {
		if svc == nil || db == nil {
			return 0, fmt.Errorf("industry_snapshot_sync: service or database is nil")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		runDate := time.Now().UTC()
		aggregates, err := loadIndustryAggregates(ctx, db, runDate, log)
		if err != nil {
			return 0, err
		}
		count, err := svc.BuildSnapshots(ctx, runDate, aggregates)
		if err != nil {
			return 0, fmt.Errorf("industry_snapshot_sync: persist: %w", err)
		}
		log.Info("industry_snapshot_sync: complete", zap.Int("rows", count))
		return count, nil
	}
}

type industryAccumulator struct {
	aggregate  service.IndustryAggregate
	changes    map[string][]float64
	ztCount    int
	capital    float64
	capitalN   int
	sentiment  []float64
	prosperity []float64
}

func loadIndustryAggregates(ctx context.Context, db *gorm.DB, runDate time.Time, log *zap.Logger) ([]service.IndustryAggregate, error) {
	date := time.Date(runDate.Year(), runDate.Month(), runDate.Day(), 0, 0, 0, 0, time.UTC)
	var stocks []model.Stock
	if err := db.WithContext(ctx).Where("is_active = ?", 1).Find(&stocks).Error; err != nil {
		return nil, fmt.Errorf("industry_snapshot_sync: load stocks: %w", err)
	}
	if len(stocks) == 0 {
		return nil, fmt.Errorf("industry_snapshot_sync: no active stocks")
	}
	classified := 0
	for _, stock := range stocks {
		if stock.IndustryCode.Valid && strings.TrimSpace(stock.IndustryCode.String) != "" {
			classified++
		}
	}
	coverage := float64(classified) / float64(len(stocks))
	if coverage < industryCoverageGate {
		return nil, fmt.Errorf("industry_snapshot_sync: industry coverage %.2f below %.2f", coverage, industryCoverageGate)
	}

	var klines []model.KlineDaily
	start := date.AddDate(0, 0, -30)
	if err := db.WithContext(ctx).Where("trade_date >= ? AND trade_date <= ?", start, date).
		Order("ts_code asc, trade_date asc").Find(&klines).Error; err != nil {
		return nil, fmt.Errorf("industry_snapshot_sync: load klines: %w", err)
	}
	history := make(map[string][]model.KlineDaily, len(klines))
	for _, kline := range klines {
		history[kline.TSCode] = append(history[kline.TSCode], kline)
	}

	acc := make(map[string]*industryAccumulator)
	for _, stock := range stocks {
		if !stock.IndustryCode.Valid || strings.TrimSpace(stock.IndustryCode.String) == "" {
			continue
		}
		code := stock.IndustryCode.String
		item := acc[code]
		if item == nil {
			item = &industryAccumulator{
				aggregate: service.IndustryAggregate{IndustryCode: code, IndustryName: stock.Industry.String},
				changes:   make(map[string][]float64),
			}
			acc[code] = item
		}
		item.aggregate.MemberCount++
		rows := history[stock.TSCode]
		if len(rows) == 0 {
			continue
		}
		for _, window := range []int{1, 5, 20} {
			limit := window
			if len(rows) < limit {
				limit = len(rows)
			}
			var total float64
			valid := 0
			for _, row := range rows[len(rows)-limit:] {
				if row.ChangePct.Valid {
					total += row.ChangePct.Decimal.InexactFloat64()
					valid++
				}
			}
			if valid > 0 {
				key := fmt.Sprintf("%dd", window)
				item.changes[key] = append(item.changes[key], total/float64(valid))
			}
		}
	}

	var topLists []model.TopList
	if err := db.WithContext(ctx).Where("trade_date = ?", date).Find(&topLists).Error; err != nil {
		log.Warn("industry_snapshot_sync: top_list unavailable", zap.Error(err))
	} else {
		for _, row := range topLists {
			stock, ok := findStock(stocks, row.TSCode)
			if !ok || !stock.IndustryCode.Valid {
				continue
			}
			item := acc[stock.IndustryCode.String]
			if row.NetAmount.Valid {
				item.capital += row.NetAmount.Decimal.InexactFloat64()
				item.capitalN++
			}
		}
	}

	var ztRows []model.ZtPool
	if err := db.WithContext(ctx).Where("trade_date = ?", date).Find(&ztRows).Error; err != nil {
		log.Warn("industry_snapshot_sync: zt_pool unavailable", zap.Error(err))
	} else {
		for _, row := range ztRows {
			stock, ok := findStock(stocks, row.TSCode)
			if ok && stock.IndustryCode.Valid {
				acc[stock.IndustryCode.String].ztCount++
			}
		}
	}

	var newsRows []model.News
	if err := db.WithContext(ctx).Where("pub_time <= ?", date.AddDate(0, 0, 1)).Find(&newsRows).Error; err != nil {
		log.Warn("industry_snapshot_sync: news unavailable", zap.Error(err))
	} else {
		for _, row := range newsRows {
			stock, ok := findStock(stocks, row.TSCode)
			if !ok || !stock.IndustryCode.Valid {
				continue
			}
			value := 50.0
			switch strings.ToLower(row.Sentiment) {
			case model.NewsSentimentPositive:
				value = 100
			case model.NewsSentimentNegative:
				value = 0
			}
			acc[stock.IndustryCode.String].sentiment = append(acc[stock.IndustryCode.String].sentiment, value)
		}
	}

	var financeRows []model.FinancialIncome
	if err := db.WithContext(ctx).Where("report_date <= ?", date).Find(&financeRows).Error; err != nil {
		log.Warn("industry_snapshot_sync: financial_income unavailable", zap.Error(err))
	} else {
		for _, row := range financeRows {
			stock, ok := findStock(stocks, row.TSCode)
			if ok && stock.IndustryCode.Valid && row.NPParentYoY.Valid {
				acc[stock.IndustryCode.String].prosperity = append(acc[stock.IndustryCode.String].prosperity, row.NPParentYoY.Decimal.InexactFloat64())
			}
		}
	}

	items := make([]*industryAccumulator, 0, len(acc))
	for _, item := range acc {
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].aggregate.IndustryCode < items[j].aggregate.IndustryCode })
	for _, item := range items {
		item.aggregate.ChangePct1D = mean(item.changes["1d"])
		item.aggregate.ChangePct5D = mean(item.changes["5d"])
		item.aggregate.ChangePct20D = mean(item.changes["20d"])
		item.aggregate.NetInflow = item.capital
		if item.aggregate.MemberCount > 0 && len(item.changes["20d"]) > 0 {
			positive := 0
			for _, value := range item.changes["20d"] {
				if value > 0 {
					positive++
				}
			}
			crowding := float64(positive) / float64(item.aggregate.MemberCount) * 100
			item.aggregate.Input.Crowding = &crowding
		}
		if item.capitalN > 0 {
			item.aggregate.Input.Capital = &item.aggregate.NetInflow
		}
		if item.ztCount > 0 && item.aggregate.MemberCount > 0 {
			theme := float64(item.ztCount) / float64(item.aggregate.MemberCount) * 100
			item.aggregate.Input.ThemeHeat = &theme
		}
		if len(item.sentiment) > 0 {
			sentiment := mean(item.sentiment)
			item.aggregate.Input.Sentiment = &sentiment
		}
		if len(item.prosperity) > 0 {
			prosperity := mean(item.prosperity)
			item.aggregate.Input.Prosperity = &prosperity
		}
	}

	// Normalize each cross-sectional dimension after raw aggregation.
	normalizeDimension(items, "momentum", func(item *industryAccumulator) *float64 { return item.inputRaw("20d") })
	normalizeDimension(items, "capital", func(item *industryAccumulator) *float64 { return item.aggregate.Input.Capital })
	normalizeDimension(items, "theme_heat", func(item *industryAccumulator) *float64 { return item.aggregate.Input.ThemeHeat })
	normalizeDimension(items, "sentiment", func(item *industryAccumulator) *float64 { return item.aggregate.Input.Sentiment })
	normalizeDimension(items, "prosperity", func(item *industryAccumulator) *float64 { return item.aggregate.Input.Prosperity })

	out := make([]service.IndustryAggregate, 0, len(items))
	for _, item := range items {
		out = append(out, item.aggregate)
	}
	return out, nil
}

func (a *industryAccumulator) inputRaw(window string) *float64 {
	value := mean(a.changes[window])
	if len(a.changes[window]) == 0 {
		return nil
	}
	return &value
}

func normalizeDimension(items []*industryAccumulator, name string, getter func(*industryAccumulator) *float64) {
	values := make([]float64, 0, len(items))
	indices := make([]int, 0, len(items))
	for i, item := range items {
		value := getter(item)
		if value != nil {
			values = append(values, *value)
			indices = append(indices, i)
		}
	}
	normalized := service.RobustNormalize(values)
	for i, index := range indices {
		value := normalized[i]
		switch name {
		case "momentum":
			items[index].aggregate.Input.Momentum = &value
		case "capital":
			items[index].aggregate.Input.Capital = &value
		case "theme_heat":
			items[index].aggregate.Input.ThemeHeat = &value
		case "sentiment":
			items[index].aggregate.Input.Sentiment = &value
		case "prosperity":
			items[index].aggregate.Input.Prosperity = &value
		}
	}
}

func findStock(stocks []model.Stock, tsCode string) (model.Stock, bool) {
	for _, stock := range stocks {
		if stock.TSCode == tsCode {
			return stock, true
		}
	}
	return model.Stock{}, false
}

func mean(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	var total float64
	for _, value := range values {
		total += value
	}
	return total / float64(len(values))
}
