// Package service — market service implementation.
//
// MarketService is the read-side facade for the A-share market catalog:
// stocks, indices, industries, klines, and live quotes.
//
// Read strategy (Phase G4.2):
//
//	stock / index_basic / industry  → DB-first (these are catalog
//	                                  tables maintained by G4.3 jobs;
//	                                  until those jobs land, the
//	                                  tables may be empty and the
//	                                  endpoint returns []).
//	kline_daily                     → DB-first; on DB miss, fall
//	                                  through to source.Manager and
//	                                  (best-effort) write back so the
//	                                  next request is a hit.
//	kline_30m                       → live-only, no DB persistence
//	                                  in this phase (intraday is too
//	                                  short-lived).
//	quote_realtime                  → live-only, never persisted (a
//	                                  periodic snapshot job in G4.3
//	                                  will populate quote_realtime).
package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source"
)

// ---- DTOs ----

// StockSummary is the slim view of a stock used by list endpoints.
type StockSummary struct {
	TSCode       string  `json:"ts_code"`
	Symbol       string  `json:"symbol"`
	Name         string  `json:"name"`
	IndustryCode *string `json:"industry_code,omitempty"`
	Market       string  `json:"market"`
	IsActive     int     `json:"is_active"`
}

// StockDetail extends StockSummary with listing / delisting dates.
type StockDetail struct {
	StockSummary
	ListDate   *time.Time `json:"list_date,omitempty"`
	DelistDate *time.Time `json:"delist_date,omitempty"`
}

// ListStocksFilter is the input to ListStocks.
type ListStocksFilter struct {
	Market   string // exact match on stock.market; "" = no filter
	IsActive *int   // nil = no filter; otherwise exact match on is_active
	Keyword  string // fuzzy match on ts_code / symbol / name; "" = no filter
	Limit    int    // page size; 1 <= limit <= 500
	Offset   int    // page start; >= 0
}

// ListStocksResult bundles a paged slice with the total count.
type ListStocksResult struct {
	Items  []StockSummary `json:"items"`
	Total  int            `json:"total"`
	Limit  int            `json:"limit"`
	Offset int            `json:"offset"`
}

// KlineBar is the unified shape returned for both daily and 30m periods.
type KlineBar struct {
	TSCode    string              `json:"ts_code"`
	Period    string              `json:"period"` // "daily" or "30m"
	TradeTime time.Time           `json:"trade_time"`
	Open      decimal.NullDecimal `json:"open,omitempty"`
	High      decimal.NullDecimal `json:"high,omitempty"`
	Low       decimal.NullDecimal `json:"low,omitempty"`
	Close     decimal.NullDecimal `json:"close,omitempty"`
	Vol       decimal.NullDecimal `json:"vol,omitempty"`
	Amount    decimal.NullDecimal `json:"amount,omitempty"`
	ChangePct decimal.NullDecimal `json:"change_pct,omitempty"`
}

// QuoteSnapshot = model.QuoteRealtime (typed alias for future reshape).
type QuoteSnapshot = model.QuoteRealtime

// IndexBasic / Industry are pass-throughs of the model types.
type IndexBasic = model.IndexBasic
type Industry = model.Industry

// ---- service ----

// MarketService serves the read API for market data.
type MarketService struct {
	db  *gorm.DB
	mgr *source.Manager
	log *zap.Logger
}

// NewMarketService wires the service to GORM + source.Manager.
//
// db and mgr must both be non-nil — panics otherwise so boot fails fast
// instead of nil-derefing on first request. log may be nil (noop).
func NewMarketService(db *gorm.DB, mgr *source.Manager, log *zap.Logger) *MarketService {
	if db == nil {
		panic("service.MarketService: db is required")
	}
	if mgr == nil {
		panic("service.MarketService: mgr is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &MarketService{db: db, mgr: mgr, log: log}
}

const (
	defaultListLimit = 50
	maxListLimit     = 500
)

var validPeriods = map[string]struct{}{
	"daily": {},
	"30m":   {},
}

var validMarkets = map[string]struct{}{
	"":   {},
	"SH": {},
	"SZ": {},
	"BJ": {},
}

// ---- ListStocks ----

// ListStocks returns a page of stocks filtered by market / is_active.
//
// Implementation: pure GORM read against the `stock` table. The catalog
// is populated by the G4.3 stock_list_sync job; until that lands the
// table may be empty (returns [] not 500).
func (s *MarketService) ListStocks(ctx context.Context, f ListStocksFilter) (ListStocksResult, error) {
	if _, ok := validMarkets[f.Market]; !ok {
		return ListStocksResult{}, Wrap(
			fmt.Sprintf("ListStocks:bad-market:%s", f.Market),
			ErrBadRequest,
		)
	}
	if f.Limit <= 0 {
		f.Limit = defaultListLimit
	}
	if f.Limit > maxListLimit {
		f.Limit = maxListLimit
	}
	if f.Offset < 0 {
		f.Offset = 0
	}

	q := s.db.WithContext(ctx).Model(&model.Stock{})
	if f.Market != "" {
		q = q.Where("market = ?", f.Market)
	}
	if f.IsActive != nil {
		q = q.Where("is_active = ?", *f.IsActive)
	}
	if kw := strings.TrimSpace(f.Keyword); kw != "" {
		like := "%" + kw + "%"
		q = q.Where("ts_code LIKE ? OR symbol LIKE ? OR name LIKE ?", like, like, like)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return ListStocksResult{}, Wrap("ListStocks:count", err)
	}

	var rows []model.Stock
	if err := q.Order("ts_code asc").
		Limit(f.Limit).
		Offset(f.Offset).
		Find(&rows).Error; err != nil {
		return ListStocksResult{}, Wrap("ListStocks:find", err)
	}

	items := make([]StockSummary, 0, len(rows))
	for _, st := range rows {
		items = append(items, toStockSummary(st))
	}
	return ListStocksResult{
		Items:  items,
		Total:  int(total),
		Limit:  f.Limit,
		Offset: f.Offset,
	}, nil
}

// ---- GetStock ----

// GetStock returns one stock by ts_code ("600000.SH" format).
func (s *MarketService) GetStock(ctx context.Context, tsCode string) (StockDetail, error) {
	tsCode = strings.TrimSpace(tsCode)
	if err := validateTsCode(tsCode); err != nil {
		return StockDetail{}, err
	}

	var st model.Stock
	err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).First(&st).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return StockDetail{}, Wrap("GetStock:"+tsCode, ErrNotFound)
		}
		return StockDetail{}, Wrap("GetStock:"+tsCode, err)
	}
	return toStockDetail(st), nil
}

// ---- GetKline ----

// GetKline returns bars for tsCode. `period` is one of {"daily", "30m"}.
//
//	"daily": DB-first. If the requested [start, end] window is empty
//	         in DB, fall through to source.Manager and (best-effort)
//	         write the returned rows back to DB.
//	"30m":   live-only via source.Manager (no DB read or write).
//
// start / end are inclusive. Zero time means "no lower/upper bound"
// for daily; for 30m they're ignored (we always pull today's session).
func (s *MarketService) GetKline(ctx context.Context, tsCode, period string, start, end time.Time) ([]KlineBar, error) {
	tsCode = strings.TrimSpace(tsCode)
	if err := validateTsCode(tsCode); err != nil {
		return nil, err
	}
	period = strings.ToLower(strings.TrimSpace(period))
	if period == "" {
		period = "daily"
	}
	if _, ok := validPeriods[period]; !ok {
		return nil, Wrap(fmt.Sprintf("GetKline:bad-period:%s", period), ErrBadRequest)
	}

	switch period {
	case "daily":
		return s.getKlineDaily(ctx, tsCode, start, end)
	case "30m":
		return s.getKline30M(ctx, tsCode)
	}
	return nil, Wrap("GetKline:unreachable", ErrBadRequest)
}

func (s *MarketService) getKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]KlineBar, error) {
	q := s.db.WithContext(ctx).Model(&model.KlineDaily{}).Where("ts_code = ?", tsCode)
	if !start.IsZero() {
		q = q.Where("trade_date >= ?", start)
	}
	if !end.IsZero() {
		q = q.Where("trade_date <= ?", end)
	}

	var rows []model.KlineDaily
	if err := q.Order("trade_date asc").Find(&rows).Error; err != nil {
		return nil, Wrap("GetKline:db-find", err)
	}

	// DB miss → fall through to source + best-effort write-back.
	if len(rows) == 0 {
		upstream, err := s.mgr.FetchKlineDaily(ctx, tsCode, start, end)
		if err != nil {
			return nil, s.mapSourceErr("GetKline", err)
		}
		s.persistKlineDaily(ctx, upstream)
		rows = upstream
	}

	out := make([]KlineBar, len(rows))
	for i, r := range rows {
		out[i] = KlineBar{
			TSCode:    r.TSCode,
			Period:    "daily",
			TradeTime: r.TradeDate,
			Open:      r.Open,
			High:      r.High,
			Low:       r.Low,
			Close:     r.Close,
			Vol:       r.Vol,
			Amount:    r.Amount,
			ChangePct: r.ChangePct,
		}
	}
	return out, nil
}

func (s *MarketService) getKline30M(ctx context.Context, tsCode string) ([]KlineBar, error) {
	now := time.Now()
	rows, err := s.mgr.FetchKline30M(ctx, tsCode, now)
	if err != nil {
		return nil, s.mapSourceErr("GetKline", err)
	}
	out := make([]KlineBar, len(rows))
	for i, r := range rows {
		out[i] = KlineBar{
			TSCode:    r.TSCode,
			Period:    "30m",
			TradeTime: r.TradeTime,
			Open:      r.Open,
			High:      r.High,
			Low:       r.Low,
			Close:     r.Close,
			Vol:       r.Vol,
			Amount:    r.Amount,
		}
	}
	return out, nil
}

// persistKlineDaily writes upstream rows back to kline_daily. Best-
// effort: a failure is logged but does not fail the request.
func (s *MarketService) persistKlineDaily(ctx context.Context, rows []model.KlineDaily) {
	if len(rows) == 0 {
		return
	}
	if err := s.db.WithContext(ctx).Save(rows).Error; err != nil {
		s.log.Warn("kline_daily write-back failed (cache miss next time too)",
			zap.Int("rows", len(rows)),
			zap.Error(err),
		)
	}
}

// ---- GetQuote ----

// GetQuote returns the latest snapshot for one stock.
func (s *MarketService) GetQuote(ctx context.Context, tsCode string) (QuoteSnapshot, error) {
	return s.getQuoteOne(ctx, tsCode)
}

// GetQuotesBatch returns snapshots for many codes. Quotes are NOT
// persisted in this phase.
func (s *MarketService) GetQuotesBatch(ctx context.Context, tsCodes []string) ([]QuoteSnapshot, error) {
	if len(tsCodes) == 0 {
		return nil, Wrap("GetQuotesBatch:empty", ErrBadRequest)
	}
	for _, c := range tsCodes {
		if err := validateTsCode(c); err != nil {
			return nil, err
		}
	}
	out, err := s.mgr.FetchQuoteRealtime(ctx, tsCodes)
	if err != nil {
		return nil, s.mapSourceErr("GetQuotesBatch", err)
	}
	if len(out) == 0 {
		return nil, Wrap("GetQuotesBatch:empty", ErrNotFound)
	}
	return out, nil
}

func (s *MarketService) getQuoteOne(ctx context.Context, tsCode string) (QuoteSnapshot, error) {
	tsCode = strings.TrimSpace(tsCode)
	if err := validateTsCode(tsCode); err != nil {
		return QuoteSnapshot{}, err
	}
	out, err := s.mgr.FetchQuoteRealtime(ctx, []string{tsCode})
	if err != nil {
		return QuoteSnapshot{}, s.mapSourceErr("GetQuote", err)
	}
	if len(out) == 0 {
		return QuoteSnapshot{}, Wrap("GetQuote:"+tsCode, ErrNotFound)
	}
	return out[0], nil
}

// ---- ListIndexes ----

// ListIndexes returns the index catalog.
func (s *MarketService) ListIndexes(ctx context.Context) ([]IndexBasic, error) {
	var rows []model.IndexBasic
	if err := s.db.WithContext(ctx).
		Order("ts_code asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap("ListIndexes", err)
	}
	return rows, nil
}

// ---- ListIndustries ----

// ListIndustries returns the industry classification tree.
func (s *MarketService) ListIndustries(ctx context.Context) ([]Industry, error) {
	var rows []model.Industry
	if err := s.db.WithContext(ctx).
		Order("level asc, code asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap("ListIndustries", err)
	}
	return rows, nil
}

// ---- helpers ----

// ValidateTsCode is the exported version of validateTsCode. Used by
// the HTTP layer to filter user-supplied codes before they reach
// the batch service (so a single bad code in a batch doesn't fail
// the whole call).
func ValidateTsCode(tsCode string) error { return validateTsCode(tsCode) }

// NormalizeTsCodeInput turns loose user input into the canonical
// ts_code form where possible. G25.3: 用户在预测框里输入裸 6 位代码
// （"688432"）会被 validateTsCode 拒成 400——这里补市场后缀：
// 首位 6/9 → SH、0/3 → SZ、4/8 → BJ（92 开头是北交所新号段，
// 优先于 9→SH 的 B 股规则）、5 → SH。已有后缀的输入只做
// trim + 大写。无法识别时原样返回，交给 validateTsCode 兜底。
// service 不 import source（依赖方向相反），推断规则与
// source/akshare 的 inferMarketFromPrefix 保持一致——两处若发散，
// validateTsCode 会拒绝非法形式。
func NormalizeTsCodeInput(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	if s == "" {
		return s
	}
	// 已带后缀（"600519.SH"）：规整大小写即可
	if idx := strings.LastIndex(s, "."); idx == len(s)-3 && idx > 0 {
		return s
	}
	if len(s) == 6 && isAllDigits(s) {
		return s + "." + inferMarketSuffix(s)
	}
	return s
}

func isAllDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func inferMarketSuffix(code6 string) string {
	if len(code6) >= 2 && code6[:2] == "92" {
		// 920xxx：北交所 2024 年起启用的新号段，先于 9→SH 判断
		return "BJ"
	}
	switch code6[0] {
	case '0', '3':
		return "SZ"
	case '4', '8':
		return "BJ"
	default: // 6 / 9(B股) / 5(基金) 等 → 沪市
		return "SH"
	}
}

// validateTsCode rejects malformed ts_codes at the service boundary.
func validateTsCode(tsCode string) error {
	if tsCode == "" {
		return Wrap("validateTsCode:empty", ErrBadRequest)
	}
	idx := strings.LastIndex(tsCode, ".")
	if idx <= 0 || idx == len(tsCode)-1 {
		return Wrap(fmt.Sprintf("validateTsCode:%s", tsCode), ErrBadRequest)
	}
	sym := tsCode[:idx]
	mkt := tsCode[idx+1:]
	switch mkt {
	case "SH", "SZ", "BJ":
	default:
		return Wrap(fmt.Sprintf("validateTsCode:bad-market:%s", mkt), ErrBadRequest)
	}
	if len(sym) < 1 || len(sym) > 9 {
		return Wrap(fmt.Sprintf("validateTsCode:bad-symbol:%s", sym), ErrBadRequest)
	}
	for _, r := range sym {
		if r < '0' || r > '9' {
			return Wrap(fmt.Sprintf("validateTsCode:non-digit:%s", sym), ErrBadRequest)
		}
	}
	return nil
}

// mapSourceErr converts source sentinels to service sentinels.
func (s *MarketService) mapSourceErr(op string, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, source.ErrNoData):
		return Wrap(op, ErrNotFound)
	case errors.Is(err, source.ErrBadRequest):
		return Wrap(op, ErrBadRequest)
	case errors.Is(err, source.ErrNotImplemented),
		errors.Is(err, source.ErrSourceUnavailable),
		errors.Is(err, source.ErrRateLimited),
		errors.Is(err, source.ErrInvalidResponse):
		return Wrap(op, ErrSourceError)
	}
	return Wrap(op, ErrSourceError)
}

func toStockSummary(s model.Stock) StockSummary {
	out := StockSummary{
		TSCode:   s.TSCode,
		Symbol:   s.Symbol,
		Name:     s.Name,
		Market:   s.Market,
		IsActive: s.IsActive,
	}
	if s.IndustryCode.Valid {
		v := s.IndustryCode.String
		out.IndustryCode = &v
	}
	return out
}

func toStockDetail(s model.Stock) StockDetail {
	d := StockDetail{
		StockSummary: toStockSummary(s),
	}
	if s.ListDate.Valid {
		v := s.ListDate.Time
		d.ListDate = &v
	}
	if s.DelistDate.Valid {
		v := s.DelistDate.Time
		d.DelistDate = &v
	}
	return d
}