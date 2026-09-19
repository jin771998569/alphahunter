package service

import (
	"context"
	"database/sql"
	"fmt"
	"sort"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
	"alphahunter/source"
)

// TopListService is the persistence layer for the top_list table
// (Phase G17). Mirrors ChipService's design: thin wrapper around
// gorm.DB that exposes the few operations the rest of the app
// needs (sync a daily batch, fetch a day's snapshot, fetch a
// single code's history). Source fetches happen in jobs/, not
// here, so the service has no source.Manager dependency.
//
// Upsert strategy matches ChipService: exists-check on the
// natural key (ts_code + trade_date + net_buy_actor-or-empty
// to handle the NULL-actor case) → Insert or Update. The natural
// key covers one (ts_code, trade_date, actor) triplet, so a
// stock that hits the top list under multiple seats gets one
// row per (ts_code, trade_date, actor) tuple. G16.7 / G17.x can
// upgrade to a unique index + ON CONFLICT later if multi-replica
// write contention becomes a problem in production.
type TopListService struct {
	db  *gorm.DB
	log *zap.Logger
}

// NewTopListService wires the service. log may be nil (noop).
func NewTopListService(db *gorm.DB, log *zap.Logger) *TopListService {
	if log == nil {
		log = zap.NewNop()
	}
	return &TopListService{db: db, log: log}
}

// SyncDaily upserts a daily batch of top_list rows. Used by
// jobs.TopListSync after it pulls from the source; not exported
// to the API layer (the API uses GetByDate / GetByCode).
//
// source.ErrNoData for the date is a normal outcome (holidays,
// pre-publish windows) — we return nil rather than propagating
// the error so the nightly job's job_log row reads as success
// and the next run gets a fresh attempt.
func (s *TopListService) SyncDaily(ctx context.Context, tradeDate time.Time, rows []model.TopList) error {
	if tradeDate.IsZero() {
		return ErrBadRequest
	}
	if len(rows) == 0 {
		// Nothing to write. No error; the caller's job_log
		// records 0 rows for the run.
		return nil
	}
	for i := range rows {
		if err := s.upsertOne(ctx, &rows[i]); err != nil {
			return Wrap(fmt.Sprintf("TopList.SyncDaily:upsert %s: %v", rows[i].TSCode, err), ErrInternal)
		}
	}
	s.log.Info("top_list sync complete",
		zap.Time("trade_date", tradeDate),
		zap.Int("rows", len(rows)),
	)
	return nil
}

// upsertOne inserts the row, or updates the existing one if the
// natural key matches. G16.7: replaced the exists-check
// pattern with a single `clause.OnConflict` upsert so the
// write is atomic at the DB layer. Multi-replica concurrent
// inserts of the same (ts_code, trade_date, net_buy_actor)
// are now safe — the unique index `uk_tl_code_date_actor`
// serialises them and the loser gets updated in place.
//
// NetBuyActor is a plain `string` (not sql.NullString) per the
// G16.7 schema change — empty string is the canonical "no
// actor info" marker, which makes the unique index work in
// MySQL (NULL is treated as distinct and would break upsert).
func (s *TopListService) upsertOne(ctx context.Context, row *model.TopList) error {
	return s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "ts_code"},
			{Name: "trade_date"},
			{Name: "net_buy_actor"},
		},
		DoUpdates: clause.Assignments(map[string]any{
			"name":           row.Name,
			"close":          row.Close,
			"pct_change":     row.PctChange,
			"turnover_rate":  row.TurnoverRate,
			"amount":         row.Amount,
			"l_sell":         row.LSell,
			"l_buy":          row.LBuy,
			"l_amount":       row.LAmount,
			"net_amount":     row.NetAmount,
			"net_rate":       row.NetRate,
			"amount_rate":    row.AmountRate,
			"float_values":   row.FloatValues,
			"reason":         row.Reason,
			"net_sell_actor": row.NetSellActor,
			"updated_at":     time.Now(),
		}),
	}).Create(row).Error
}

// GetByDate returns every top_list row for tradeDate, ordered by
// ts_code so the UI can render a stable list. Returns an empty
// slice (not an error) when no rows exist for the date — the
// handler maps that to a "no data" state.
//
// G24.6: range query ('YYYY-MM-DD' 字符串) instead of time.Time
// equality — trade_date 是 DATE 列，job 写入侧用上海 00:00，而
// handler 的 time.Parse 产出 UTC 00:00，经 DSN loc=Local 序列化成
// 08:00，等值比较永远不命中（G19 ai_pick 同坑同修法）。
func (s *TopListService) GetByDate(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	if tradeDate.IsZero() {
		return nil, ErrBadRequest
	}
	startOfDay := tradeDate.Format("2006-01-02")
	endOfDay := tradeDate.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.TopList
	if err := s.db.WithContext(ctx).
		Where("trade_date >= ? AND trade_date < ?", startOfDay, endOfDay).
		Order("ts_code asc, id asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("TopList.GetByDate: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetLatestWithFallback walks back day by day from asOf (inclusive)
// up to `lookback` days and returns the most recent date that has
// top_list rows, together with those rows. G25.2: 周末 / 节假日打开
// 页面时自动落到最近一个交易日的数据（周日 → 周五），前端把展示
// 日期替换成返回的 actual。lookback 语义为"最多往回看几天"（含
// asOf 当天），clamped to [1, 14]。
//
// 全部日期都无数据时返回 (asOf, empty slice, nil) —— 调用方按
// "no data" 处理，与 GetByDate 的空语义一致。
func (s *TopListService) GetLatestWithFallback(ctx context.Context, asOf time.Time, lookback int) (time.Time, []model.TopList, error) {
	if asOf.IsZero() {
		return asOf, nil, ErrBadRequest
	}
	if lookback < 1 {
		lookback = 1
	}
	if lookback > 14 {
		lookback = 14
	}
	for i := 0; i < lookback; i++ {
		d := asOf.AddDate(0, 0, -i)
		rows, err := s.GetByDate(ctx, d)
		if err != nil {
			return asOf, nil, err
		}
		if len(rows) > 0 {
			return d, rows, nil
		}
	}
	return asOf, []model.TopList{}, nil
}

// TopListWeeklyItem is one stock's aggregated top-list footprint in
// a calendar week (G25.2 周汇总视图).
type TopListWeeklyItem struct {
	TSCode         string
	Name           sql.NullString
	BoardDays      int             // 上榜交易日数（当周内 distinct trade_date）
	TotalBuy       decimal.Decimal // 龙虎榜买入额合计
	TotalSell      decimal.Decimal // 龙虎榜卖出额合计
	TotalNet       decimal.Decimal // 龙虎榜净额合计
	TotalAmount    decimal.Decimal // 市场总成交额合计
	LastClose      decimal.NullDecimal
	LastPctChange  decimal.NullDecimal
	LastTradeDate  time.Time
	Reasons        []string
}

// GetWeekly aggregates top_list rows over the calendar week
// (Monday..Sunday) containing `day`, one item per ts_code sorted by
// 龙虎榜净额 desc. tradeDays is the count of distinct dates with
// rows inside the week. Week bounds are computed in the server's
// local timezone and compared via 'YYYY-MM-DD' strings — same
// DATE-column discipline as GetByDate (G24.6).
func (s *TopListService) GetWeekly(ctx context.Context, day time.Time) (weekStart, weekEnd time.Time, tradeDays int, items []TopListWeeklyItem, err error) {
	if day.IsZero() {
		return weekStart, weekEnd, 0, nil, ErrBadRequest
	}
	// Monday of the week: Go weekday Sunday=0..Saturday=6
	offset := (int(day.Weekday()) + 6) % 7
	weekStart = time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, day.Location()).AddDate(0, 0, -offset)
	weekEnd = weekStart.AddDate(0, 0, 6)

	start := weekStart.Format("2006-01-02")
	end := weekEnd.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.TopList
	if err = s.db.WithContext(ctx).
		Where("trade_date >= ? AND trade_date < ?", start, end).
		Order("trade_date asc, ts_code asc").
		Find(&rows).Error; err != nil {
		return weekStart, weekEnd, 0, nil, Wrap(fmt.Sprintf("TopList.GetWeekly: %v", err), ErrInternal)
	}

	type agg struct {
		item     TopListWeeklyItem
		dates    map[string]struct{}
		reasons  map[string]struct{}
		lastDate time.Time
	}
	byCode := make(map[string]*agg)
	for _, r := range rows {
		a, ok := byCode[r.TSCode]
		if !ok {
			a = &agg{
				item: TopListWeeklyItem{
					TSCode: r.TSCode,
					Name:   r.Name,
				},
				dates:   map[string]struct{}{},
				reasons: map[string]struct{}{},
			}
			byCode[r.TSCode] = a
		}
		dateKey := r.TradeDate.Format("2006-01-02")
		a.dates[dateKey] = struct{}{}
		if r.TradeDate.After(a.lastDate) {
			a.lastDate = r.TradeDate
			a.item.LastTradeDate = r.TradeDate
			a.item.LastClose = r.Close
			a.item.LastPctChange = r.PctChange
			// 名字以后一个交易日覆盖的为准（改名 / 停牌复牌）
			a.item.Name = r.Name
		}
		if r.LBuy.Valid {
			a.item.TotalBuy = a.item.TotalBuy.Add(r.LBuy.Decimal)
		}
		if r.LSell.Valid {
			a.item.TotalSell = a.item.TotalSell.Add(r.LSell.Decimal)
		}
		if r.NetAmount.Valid {
			a.item.TotalNet = a.item.TotalNet.Add(r.NetAmount.Decimal)
		}
		if r.Amount.Valid {
			a.item.TotalAmount = a.item.TotalAmount.Add(r.Amount.Decimal)
		}
		if r.Reason.Valid && r.Reason.String != "" {
			a.reasons[r.Reason.String] = struct{}{}
		}
	}

	items = make([]TopListWeeklyItem, 0, len(byCode))
	seenDays := make(map[string]struct{})
	for _, a := range byCode {
		a.item.BoardDays = len(a.dates)
		for k := range a.dates {
			seenDays[k] = struct{}{}
		}
		for k := range a.reasons {
			a.item.Reasons = append(a.item.Reasons, k)
		}
		items = append(items, a.item)
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].TotalNet.GreaterThan(items[j].TotalNet)
	})
	tradeDays = len(seenDays)
	return weekStart, weekEnd, tradeDays, items, nil
}

// GetByCode returns the most recent `days` daily snapshots for
// tsCode, oldest first. The UI uses this for a per-stock history
// strip ("this stock hit the top list on N of the last 30 days").
func (s *TopListService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.TopList, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if days <= 0 {
		days = 30
	}
	if days > 365 {
		days = 365
	}
	// MySQL rejects LIMIT inside an IN subquery (ER 1235), so
	// pluck the most recent N distinct trade_dates first, then
	// fetch all rows (per actor) in those dates ordered by
	// trade_date + actor. Same pattern as zt_pool_service /
	// chip_service / large_order_service.
	var recentDates []time.Time
	if err := s.db.WithContext(ctx).
		Table("top_list").
		Select("DISTINCT trade_date").
		Where("ts_code = ?", tsCode).
		Order("trade_date desc").
		Limit(days).
		Pluck("trade_date", &recentDates).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("TopList.GetByCode:dates: %v", err), ErrInternal)
	}
	if len(recentDates) == 0 {
		return []model.TopList{}, nil
	}
	var rows []model.TopList
	err := s.db.WithContext(ctx).
		Table("top_list AS t").
		Select("t.*").
		Where("t.ts_code = ?", tsCode).
		Where("t.trade_date IN ?", recentDates).
		Order("t.trade_date asc, t.net_buy_actor asc, t.id asc").
		Find(&rows).Error
	if err != nil {
		return nil, Wrap(fmt.Sprintf("TopList.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// IsNotFound is re-exported so the handler can map "no rows" to
// HTTP 404 without importing errors into the call site.
var _ = source.ErrNoData
