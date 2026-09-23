package baostock

import (
	"context"
	"database/sql"
	"fmt"
	"sync"
	"time"

	sdk "github.com/millken/baostock"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// ClientConfig controls the public BaoStock session.
type ClientConfig struct {
	Host     string
	Port     int
	Username string
	Password string
	Timeout  time.Duration
}

func DefaultClientConfig() ClientConfig {
	cfg := sdk.DefaultConfig()
	return ClientConfig{Host: cfg.Host, Port: cfg.Port, Username: cfg.Username, Password: cfg.Password, Timeout: cfg.Timeout}
}

// Source implements source.Source for the free BaoStock service.
// BaoStock sessions are stateful, so one call is serialized from login to logout.
type Source struct {
	client *sdk.Client
	mu     sync.Mutex
	log    *zap.Logger
}

var _ source.Source = (*Source)(nil)

func New(cfg ClientConfig, log *zap.Logger) *Source {
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.Host == "" || cfg.Port == 0 || cfg.Username == "" || cfg.Password == "" || cfg.Timeout == 0 {
		defaults := DefaultClientConfig()
		if cfg.Host == "" {
			cfg.Host = defaults.Host
		}
		if cfg.Port == 0 {
			cfg.Port = defaults.Port
		}
		if cfg.Username == "" {
			cfg.Username = defaults.Username
		}
		if cfg.Password == "" {
			cfg.Password = defaults.Password
		}
		if cfg.Timeout == 0 {
			cfg.Timeout = defaults.Timeout
		}
	}
	return &Source{
		client: sdk.NewClientWithConfig(&sdk.Config{Host: cfg.Host, Port: cfg.Port, Username: cfg.Username, Password: cfg.Password, Timeout: cfg.Timeout}),
		log:    log,
	}
}

func (s *Source) Name() string { return "baostock" }

func (s *Source) withSession(ctx context.Context, fn func() error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.client.Login(ctx); err != nil {
		return source.Wrap("baostock login", source.ErrSourceUnavailable)
	}
	defer func() { _ = s.client.Logout(context.Background()) }()
	if err := fn(); err != nil {
		return classifyError(err)
	}
	return nil
}

func classifyError(err error) error {
	if err == nil {
		return nil
	}
	if errorsIsNoData(err) {
		return source.Wrap("baostock", source.ErrNoData)
	}
	return source.Wrap("baostock", source.ErrSourceUnavailable)
}

func errorsIsNoData(err error) bool {
	return err != nil && (err.Error() == "no data" || err.Error() == "无数据")
}

func (s *Source) HealthCheck(ctx context.Context) error {
	return s.withSession(ctx, func() error { return nil })
}

func (s *Source) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	var out []model.Stock
	err := s.withSession(ctx, func() error {
		date := time.Now().Format("2006-01-02")
		industryByCode := make(map[string]model.Stock)
		if err := s.client.QueryStockIndustry(ctx, "", date, func(row []string) error {
			mapped, err := mapIndustryRow(row)
			if err == nil {
				industryByCode[mapped.TSCode] = mapped
			}
			return nil
		}); err != nil {
			return err
		}
		return s.client.QueryAllStock(ctx, date, func(row []string) error {
			stock, err := mapStockRow(row)
			if err != nil {
				return nil
			}
			if industry, ok := industryByCode[stock.TSCode]; ok {
				stock.Industry = industry.Industry
				stock.IndustryCode = industry.IndustryCode
			}
			out = append(out, stock)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, source.Wrap("FetchStockList", source.ErrNoData)
	}
	return out, nil
}

func (s *Source) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	byCode := make(map[string]model.Industry)
	err := s.withSession(ctx, func() error {
		return s.client.QueryStockIndustry(ctx, "", time.Now().Format("2006-01-02"), func(row []string) error {
			mapped, err := mapIndustryRow(row)
			if err != nil {
				return nil
			}
			byCode[mapped.IndustryCode.String] = model.Industry{Code: mapped.IndustryCode.String, Name: mapped.Industry.String, Level: 1}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	out := make([]model.Industry, 0, len(byCode))
	for _, item := range byCode {
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, source.Wrap("FetchIndustryList", source.ErrNoData)
	}
	return out, nil
}

func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	var out []model.KlineDaily
	err := s.withSession(ctx, func() error {
		return s.client.QueryHistoryKDataPlus(ctx, &sdk.HistoryKDataRequest{
			Code: normalizeCode(tsCode), Fields: "date,code,open,high,low,close,volume,amount",
			StartDate: formatDate(start), EndDate: formatDate(end), Frequency: sdk.FrequencyDaily, AdjustFlag: sdk.AdjustFlagForward,
		}, func(_ []string, row []string) error {
			mapped, err := mapDailyKlineRow(row)
			if err == nil {
				out = append(out, mapped)
			}
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, source.Wrap("FetchKlineDaily", source.ErrNoData)
	}
	return out, nil
}

func formatDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02")
}

func normalizeCode(tsCode string) string {
	if len(tsCode) == 9 && tsCode[6] == '.' {
		return map[string]string{"SH": "sh", "SZ": "sz", "BJ": "bj"}[tsCode[7:]] + "." + tsCode[:6]
	}
	return tsCode
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}

func decimalValue(value string) decimal.NullDecimal {
	if value == "" || value == "-" {
		return decimal.NullDecimal{}
	}
	d, err := decimal.NewFromString(value)
	if err != nil {
		return decimal.NullDecimal{}
	}
	return decimal.NewNullDecimal(d)
}

func parseDate(value string) (time.Time, error) { return time.Parse("2006-01-02", value) }

func invalidRow(name string) error {
	return source.Wrap(fmt.Sprintf("%s malformed row", name), source.ErrInvalidResponse)
}

func notImplemented(name string) error { return source.Wrap(name, source.ErrNotImplemented) }

func (s *Source) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, notImplemented("FetchIndexList")
}
func (s *Source) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, notImplemented("FetchKline30M")
}
func (s *Source) FetchQuoteRealtime(context.Context, []string) ([]model.QuoteRealtime, error) {
	return nil, notImplemented("FetchQuoteRealtime")
}
func (s *Source) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, notImplemented("FetchFinancialBalance")
}
func (s *Source) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, notImplemented("FetchFinancialCashflow")
}
func (s *Source) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, notImplemented("FetchFinancialIncome")
}
func (s *Source) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, notImplemented("FetchFinancialIndicator")
}
func (s *Source) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, notImplemented("FetchTopList")
}
func (s *Source) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, notImplemented("FetchZtPool")
}
func (s *Source) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, notImplemented("FetchDepth")
}
func (s *Source) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, notImplemented("FetchLargeOrder")
}
func (s *Source) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, notImplemented("FetchPerFill")
}
func (s *Source) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, notImplemented("FetchPerTick")
}
