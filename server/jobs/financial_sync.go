package jobs

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source"
)

const (
	defaultFinancialMaxStocks = 300
	financialSyncTimeout      = 45 * time.Minute
)

// FinancialSyncOptions controls one bounded financial backfill run.
type FinancialSyncOptions struct {
	MaxStocksPerRun int
	RequestInterval time.Duration
	Now             func() time.Time
}

type financialDataset uint8

const (
	financialBalance financialDataset = 1 << iota
	financialCashflow
	financialIncome
	financialIndicator
)

type financialWork struct {
	code    string
	period  time.Time
	missing financialDataset
}

type financialCompleteness struct {
	balance   map[string]struct{}
	cashflow  map[string]struct{}
	income    map[string]struct{}
	indicator map[string]struct{}
}

// financialTargetPeriods returns the report periods that can be disclosed
// during the month containing now. Dates use UTC midnight because the model
// columns are SQL DATE values rather than instants.
func financialTargetPeriods(now time.Time) []time.Time {
	year := now.Year()
	period := func(y int, month time.Month, day int) time.Time {
		return time.Date(y, month, day, 0, 0, 0, 0, time.UTC)
	}

	switch now.Month() {
	case time.January, time.February, time.March:
		return []time.Time{period(year-1, time.December, 31)}
	case time.April:
		return []time.Time{
			period(year-1, time.December, 31),
			period(year, time.March, 31),
		}
	case time.July, time.August:
		return []time.Time{period(year, time.June, 30)}
	case time.October:
		return []time.Time{period(year, time.September, 30)}
	default:
		return nil
	}
}

// FinancialTargetPeriodsForTest exposes the pure period calculation without
// widening the production scheduler API.
func FinancialTargetPeriodsForTest(now time.Time) []time.Time {
	return financialTargetPeriods(now)
}

// FinancialSync incrementally fills the four financial tables for report
// periods expected during the current disclosure month. It returns successful
// RowsAffected even when some source calls fail so RunWithLogging can preserve
// both partial progress and an accurate failed status.
func FinancialSync(src source.Source, db *gorm.DB, log *zap.Logger, opts FinancialSyncOptions) func() (int, error) {
	return func() (int, error) {
		if src == nil {
			return 0, errors.New("financial_sync: source is nil")
		}
		if db == nil {
			return 0, errors.New("financial_sync: database is nil")
		}
		if log == nil {
			log = zap.NewNop()
		}

		now := time.Now
		if opts.Now != nil {
			now = opts.Now
		}
		periods := financialTargetPeriods(now())
		if len(periods) == 0 {
			log.Info("financial_sync: outside disclosure window")
			return 0, nil
		}

		limit := opts.MaxStocksPerRun
		if limit <= 0 {
			limit = defaultFinancialMaxStocks
		}
		interval := opts.RequestInterval
		if interval < 0 {
			interval = 0
		}

		ctx, cancel := context.WithTimeout(context.Background(), financialSyncTimeout)
		defer cancel()

		work, selected, err := selectFinancialWork(ctx, db, periods, limit)
		if err != nil {
			return 0, fmt.Errorf("financial_sync: select incomplete stocks: %w", err)
		}
		if len(work) == 0 {
			log.Info("financial_sync: no incomplete financial datasets",
				zap.Int("target_periods", len(periods)),
			)
			return 0, nil
		}

		log.Info("financial_sync: starting",
			zap.Int("selected_stocks", selected),
			zap.Int("work_items", len(work)),
			zap.Duration("request_interval", interval),
		)

		rows, runErr := fetchFinancialWork(ctx, src, db, work, interval, log)
		failureCount := 0
		if runErr != nil {
			failureCount = len(flattenJoinedErrors(runErr))
		}
		log.Info("financial_sync: finished",
			zap.Int("selected_stocks", selected),
			zap.Int("rows_affected", rows),
			zap.Int("failures", failureCount),
		)
		return rows, runErr
	}
}

func selectFinancialWork(
	ctx context.Context,
	db *gorm.DB,
	periods []time.Time,
	limit int,
) ([]financialWork, int, error) {
	var codes []string
	if err := db.WithContext(ctx).
		Model(&model.Stock{}).
		Where("is_active = ?", 1).
		Order("ts_code asc").
		Pluck("ts_code", &codes).Error; err != nil {
		return nil, 0, err
	}

	byPeriod := make(map[string]financialCompleteness, len(periods))
	for _, period := range periods {
		complete, err := loadFinancialCompleteness(ctx, db, period)
		if err != nil {
			return nil, 0, err
		}
		byPeriod[periodKey(period)] = complete
	}

	work := make([]financialWork, 0, limit*len(periods))
	selected := 0
	for _, code := range codes {
		stockWork := make([]financialWork, 0, len(periods))
		for _, period := range periods {
			missing := byPeriod[periodKey(period)].missingFor(code)
			if missing != 0 {
				stockWork = append(stockWork, financialWork{
					code: code, period: period, missing: missing,
				})
			}
		}
		if len(stockWork) == 0 {
			continue
		}
		work = append(work, stockWork...)
		selected++
		if selected >= limit {
			break
		}
	}
	return work, selected, nil
}

func loadFinancialCompleteness(ctx context.Context, db *gorm.DB, period time.Time) (financialCompleteness, error) {
	out := financialCompleteness{
		balance: make(map[string]struct{}), cashflow: make(map[string]struct{}),
		income: make(map[string]struct{}), indicator: make(map[string]struct{}),
	}
	queries := []struct {
		model any
		into  map[string]struct{}
	}{
		{&model.FinancialBalance{}, out.balance},
		{&model.FinancialCashflow{}, out.cashflow},
		{&model.FinancialIncome{}, out.income},
		{&model.FinancialIndicator{}, out.indicator},
	}
	for _, query := range queries {
		var codes []string
		if err := db.WithContext(ctx).Model(query.model).
			Where("report_date = ?", period).
			Pluck("ts_code", &codes).Error; err != nil {
			return financialCompleteness{}, err
		}
		for _, code := range codes {
			query.into[code] = struct{}{}
		}
	}
	return out, nil
}

func (c financialCompleteness) missingFor(code string) financialDataset {
	var missing financialDataset
	if _, ok := c.balance[code]; !ok {
		missing |= financialBalance
	}
	if _, ok := c.cashflow[code]; !ok {
		missing |= financialCashflow
	}
	if _, ok := c.income[code]; !ok {
		missing |= financialIncome
	}
	if _, ok := c.indicator[code]; !ok {
		missing |= financialIndicator
	}
	return missing
}

func fetchFinancialWork(
	ctx context.Context,
	src source.Source,
	db *gorm.DB,
	work []financialWork,
	interval time.Duration,
	log *zap.Logger,
) (int, error) {
	rowsAffected := 0
	errs := make([]error, 0)
	called := false

	pace := func() error {
		if !called {
			called = true
			return nil
		}
		if interval <= 0 {
			return nil
		}
		timer := time.NewTimer(interval)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return nil
		}
	}

	recordFailure := func(code string, period time.Time, dataset string, err error) error {
		if errors.Is(err, source.ErrNoData) || errors.Is(err, source.ErrNotImplemented) {
			log.Debug("financial_sync: optional dataset unavailable",
				zap.String("source", src.Name()),
				zap.String("ts_code", code),
				zap.String("period", period.Format("2006-01-02")),
				zap.String("dataset", dataset),
				zap.Error(err),
			)
			return nil
		}
		wrapped := fmt.Errorf("%s %s %s: %w",
			code, period.Format("2006-01-02"), dataset, err)
		if errors.Is(err, source.ErrPermissionDenied) {
			return wrapped
		}
		errs = append(errs, wrapped)
		return nil
	}

	for _, item := range work {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
			break
		}

		if item.missing&financialBalance != 0 {
			if err := pace(); err != nil {
				errs = append(errs, err)
				break
			}
			rows, err := src.FetchFinancialBalance(ctx, item.code, item.period)
			if err != nil {
				if fatalErr := recordFailure(item.code, item.period, "balance", err); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if clean, _, qualityErr := cleanFinancialBalance(rows, item.code, item.period); qualityErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "balance quality", qualityErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if n, upsertErr := upsertFinancialBalance(ctx, db, clean); upsertErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "balance upsert", upsertErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else {
				rowsAffected += n
			}
		}

		if item.missing&financialCashflow != 0 {
			if err := pace(); err != nil {
				errs = append(errs, err)
				break
			}
			rows, err := src.FetchFinancialCashflow(ctx, item.code, item.period)
			if err != nil {
				if fatalErr := recordFailure(item.code, item.period, "cashflow", err); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if clean, _, qualityErr := cleanFinancialCashflow(rows, item.code, item.period); qualityErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "cashflow quality", qualityErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if n, upsertErr := upsertFinancialCashflow(ctx, db, clean); upsertErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "cashflow upsert", upsertErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else {
				rowsAffected += n
			}
		}

		if item.missing&financialIncome != 0 {
			if err := pace(); err != nil {
				errs = append(errs, err)
				break
			}
			rows, err := src.FetchFinancialIncome(ctx, item.code, item.period)
			if err != nil {
				if fatalErr := recordFailure(item.code, item.period, "income", err); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if clean, _, qualityErr := cleanFinancialIncome(rows, item.code, item.period); qualityErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "income quality", qualityErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if n, upsertErr := upsertFinancialIncome(ctx, db, clean); upsertErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "income upsert", upsertErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else {
				rowsAffected += n
			}
		}

		if item.missing&financialIndicator != 0 {
			if err := pace(); err != nil {
				errs = append(errs, err)
				break
			}
			rows, err := src.FetchFinancialIndicator(ctx, item.code, item.period)
			if err != nil {
				if fatalErr := recordFailure(item.code, item.period, "indicator", err); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if clean, _, qualityErr := cleanFinancialIndicators(rows, item.code, item.period); qualityErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "indicator quality", qualityErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else if n, upsertErr := upsertFinancialIndicator(ctx, db, clean); upsertErr != nil {
				if fatalErr := recordFailure(item.code, item.period, "indicator upsert", upsertErr); fatalErr != nil {
					return rowsAffected, fatalErr
				}
			} else {
				rowsAffected += n
			}
		}
	}

	return rowsAffected, errors.Join(errs...)
}

func periodKey(period time.Time) string {
	return period.Format("2006-01-02")
}

type joinedErrors interface {
	Unwrap() []error
}

func flattenJoinedErrors(err error) []error {
	if err == nil {
		return nil
	}
	if joined, ok := err.(joinedErrors); ok {
		return joined.Unwrap()
	}
	return []error{err}
}
