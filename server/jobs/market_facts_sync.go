package jobs

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/facts"
	"alphahunter/model"
	"alphahunter/service"
)

const marketFactsSyncBatchSize = 5000

// MarketFactsSync rebuilds a bounded slice of the fact read model from rows
// already persisted by the existing sync jobs. It deliberately does not call
// any data source or create network fan-out.
func MarketFactsSync(db *gorm.DB, svc *service.MarketFactsService, log *zap.Logger) func() (int, error) {
	return func() (int, error) {
		if db == nil || svc == nil {
			return 0, fmt.Errorf("market_facts_sync: database or service is nil")
		}
		if log == nil {
			log = zap.NewNop()
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()

		processed := 0
		var firstErr error
		errorsSeen := 0
		record := func(label string, id uint64, rows []facts.Fact) {
			if len(rows) == 0 {
				errorsSeen++
				if firstErr == nil {
					firstErr = fmt.Errorf("market_facts_sync: %s row %d produced no valid facts", label, id)
				}
				return
			}
			for _, fact := range rows {
				if _, err := svc.Upsert(ctx, fact); err != nil {
					errorsSeen++
					if firstErr == nil {
						firstErr = fmt.Errorf("market_facts_sync: %s row %d: %w", label, id, err)
					}
					continue
				}
				processed++
			}
		}

		var quotes []model.QuoteRealtime
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&quotes).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load quotes: %w", err)
		}
		for _, row := range quotes {
			record("quote", uint64(row.ID), service.QuoteFacts(row))
		}

		var klines []model.KlineDaily
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&klines).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load klines: %w", err)
		}
		for _, row := range klines {
			record("kline", uint64(row.ID), service.KlineFacts(row))
		}

		var incomes []model.FinancialIncome
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&incomes).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load incomes: %w", err)
		}
		for _, row := range incomes {
			record("financial_income", uint64(row.ID), service.FinancialIncomeFacts(row))
		}

		var indicators []model.FinancialIndicator
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&indicators).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load indicators: %w", err)
		}
		for _, row := range indicators {
			record("financial_indicator", uint64(row.ID), service.FinancialIndicatorFacts(row))
		}

		var balances []model.FinancialBalance
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&balances).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load balances: %w", err)
		}
		for _, row := range balances {
			record("financial_balance", uint64(row.ID), service.FinancialBalanceFacts(row))
		}

		var cashflows []model.FinancialCashflow
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&cashflows).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load cashflows: %w", err)
		}
		for _, row := range cashflows {
			record("financial_cashflow", uint64(row.ID), service.FinancialCashflowFacts(row))
		}

		var news []model.News
		if err := db.WithContext(ctx).Order("id ASC").Limit(marketFactsSyncBatchSize).Find(&news).Error; err != nil {
			return processed, fmt.Errorf("market_facts_sync: load news: %w", err)
		}
		for _, row := range news {
			record("news", row.ID, service.NewsFacts(row))
		}

		log.Info("market_facts_sync: done", zap.Int("processed", processed), zap.Int("row_errors", errorsSeen))
		if firstErr != nil {
			return processed, fmt.Errorf("market_facts_sync: %d row errors: %w", errorsSeen, firstErr)
		}
		return processed, nil
	}
}
