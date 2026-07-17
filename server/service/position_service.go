package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"alphahunter/model"
)

// PositionService 负责 position（持仓）CRUD + P&L 计算。
//
// 关键约束：
//   - composite unique (portfolio_id, ts_code) — 一个组合一支股票只有一条
//     持仓记录（model 已有）
//   - 计算 P&L 时用 QuoteRealtime 最近一次 snapshot 的 price join
//   - 平均成本 (avg_cost) 用 volume-weighted average manual 计算
//     （\"调仓\" = 改 shares + avg_cost；简化 G7.4 不做 add/remove 交易流）
type PositionService struct {
	db *gorm.DB
}

func NewPositionService(db *gorm.DB) *PositionService {
	return &PositionService{db: db}
}

// PositionView 持仓 + 当前市值 + 浮动盈亏（响应端用）。
type PositionView struct {
	ID          int64           `json:"id"`
	PortfolioID int64           `json:"portfolio_id"`
	TSCode      string          `json:"ts_code"`
	Shares      int             `json:"shares"`
	AvgCost     decimal.Decimal `json:"avg_cost"`
	OpenDate    *time.Time      `json:"open_date,omitempty"`

	// P&L 字段（从 QuoteRealtime join 算）
	CurrentPrice decimal.Decimal `json:"current_price"`            // 最新 quote.price；无则 0
	CostBasis    decimal.Decimal `json:"cost_basis"`               // shares * avg_cost
	MarketValue  decimal.Decimal `json:"market_value"`             // shares * current_price
	UnrealizedPL decimal.Decimal `json:"unrealized_pl"`            // market_value - cost_basis
	PLPct        decimal.Decimal `json:"pl_pct"`                   // unrealized_pl / cost_basis * 100；无 cost_basis 时 0
}

// portfolioIDsOf 校验 portfolio 归属（防止跨 user 越权）。
func (s *PositionService) portfolioBelongsToUser(ctx context.Context, userID, portfolioID int64) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.Portfolio{}).
		Where("id = ? AND user_id = ?", portfolioID, userID).
		Count(&count).Error; err != nil {
		return false, Wrap(fmt.Sprintf("portfolioBelongsToUser:%v", err), ErrInternal)
	}
	return count > 0, nil
}

// List 列出该 portfolio 全部 position（含 P&L 视图）。
//
// 当前用户必须拥有该 portfolio，否则 ErrNotFound（不泄露存在性）。
func (s *PositionService) List(ctx context.Context, userID, portfolioID int64) ([]PositionView, error) {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}

	var rows []model.Position
	if err := s.db.WithContext(ctx).
		Where("portfolio_id = ?", portfolioID).
		Order("ts_code asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("List:%v", err), ErrInternal)
	}

	views := make([]PositionView, 0, len(rows))
	for _, p := range rows {
		v := s.buildView(ctx, p)
		views = append(views, v)
	}
	return views, nil
}

// buildView 把 model.Position + 最新 quote price 转成 PositionView。
func (s *PositionService) buildView(ctx context.Context, p model.Position) PositionView {
	v := PositionView{
		ID:          p.ID,
		PortfolioID: p.PortfolioID,
		TSCode:      p.TSCode,
		Shares:      p.Shares,
		AvgCost:     p.AvgCost,
		OpenDate:    p.OpenDate,
	}
	v.CostBasis = p.AvgCost.Mul(decimal.NewFromInt(int64(p.Shares)))
	// 拿最新 quote price（snapshot_time 倒序第一条）
	price, _ := s.latestPrice(ctx, p.TSCode)
	v.CurrentPrice = price
	v.MarketValue = price.Mul(decimal.NewFromInt(int64(p.Shares)))
	v.UnrealizedPL = v.MarketValue.Sub(v.CostBasis)
	if !v.CostBasis.IsZero() {
		v.PLPct = v.UnrealizedPL.Div(v.CostBasis).Mul(decimal.NewFromInt(100))
	}
	return v
}

// latestPrice 取 tsCode 最近一次 quote_realtime snapshot 的 price。
//
// 没数据返回 0（前端用 null 判断\"暂无报价\"）。
func (s *PositionService) latestPrice(ctx context.Context, tsCode string) (decimal.Decimal, error) {
	var q model.QuoteRealtime
	err := s.db.WithContext(ctx).
		Where("ts_code = ?", tsCode).
		Order("snapshot_time desc").
		First(&q).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return decimal.Zero, nil
		}
		return decimal.Zero, err
	}
	if !q.Price.Valid {
		return decimal.Zero, nil
	}
	return q.Price.Decimal, nil
}

// AddPositionRequest / AddPositionResult —— 加 / 调仓 position。
type AddPositionRequest struct {
	TSCode   string
	Shares   int
	AvgCost  decimal.Decimal
	OpenDate *time.Time
}

type AddPositionResult struct {
	ID int64
}

// Add 加一笔持仓（同 portfolio + ts_code 已存在时覆盖 shares + avg_cost）。
//
// G7.4 简化：不做"加仓 / 减仓交易流"，只做"覆盖式调仓"（用最新的 shares + avg_cost）。
// 真实多笔交易流（buy/sell transactions + realized P&L 跟踪）后续 G+ 阶段。
func (s *PositionService) Add(ctx context.Context, userID, portfolioID int64, req AddPositionRequest) (*AddPositionResult, error) {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}

	tsCode := strings.ToUpper(strings.TrimSpace(req.TSCode))
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if req.Shares < 0 {
		return nil, ErrBadRequest
	}
	if req.AvgCost.IsNegative() {
		return nil, ErrBadRequest
	}

	// upsert：找到就更新 shares + avg_cost；找不到就 create
	var existing model.Position
	err = s.db.WithContext(ctx).
		Where("portfolio_id = ? AND ts_code = ?", portfolioID, tsCode).
		First(&existing).Error
	if err == nil {
		// update
		existing.Shares = req.Shares
		existing.AvgCost = req.AvgCost
		if req.OpenDate != nil {
			existing.OpenDate = req.OpenDate
		}
		if err := s.db.WithContext(ctx).Save(&existing).Error; err != nil {
			return nil, Wrap(fmt.Sprintf("Add:update:%v", err), ErrInternal)
		}
		return &AddPositionResult{ID: existing.ID}, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Wrap(fmt.Sprintf("Add:find:%v", err), ErrInternal)
	}

	// create
	row := &model.Position{
		PortfolioID: portfolioID,
		TSCode:      tsCode,
		Shares:      req.Shares,
		AvgCost:     req.AvgCost,
		OpenDate:    req.OpenDate,
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("Add:create:%v", err), ErrInternal)
	}
	return &AddPositionResult{ID: row.ID}, nil
}

// Remove 按 id 删（校验归属）。
func (s *PositionService) Remove(ctx context.Context, userID, portfolioID, id int64) error {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return err
	}
	if !owns {
		return ErrNotFound
	}
	res := s.db.WithContext(ctx).
		Where("id = ? AND portfolio_id = ?", id, portfolioID).
		Delete(&model.Position{})
	if res.Error != nil {
		return Wrap(fmt.Sprintf("Remove:%v", res.Error), ErrInternal)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// PortfolioSummary 聚合该 portfolio 全部 position 的快照 + 总市值 + 总浮动盈亏。
type PortfolioSummary struct {
	PortfolioID    int64           `json:"portfolio_id"`
	PositionCount  int             `json:"position_count"`
	TotalCostBasis decimal.Decimal `json:"total_cost_basis"`
	TotalMarketVal decimal.Decimal `json:"total_market_value"`
	TotalUnrealPL  decimal.Decimal `json:"total_unrealized_pl"`
	PLPct          decimal.Decimal `json:"pl_pct"`
	Positions      []PositionView  `json:"positions"`
}

// Summary 取 portfolio summary（带 ownership 校验）。
func (s *PositionService) Summary(ctx context.Context, userID, portfolioID int64) (*PortfolioSummary, error) {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}
	return s.summaryInternal(ctx, portfolioID)
}

// SummaryInternal 同 Summary 但跳过 ownership 校验（service 内部 /
// daily job 用，调用方需自行保证 portfolioID 合法）。
func (s *PositionService) SummaryInternal(ctx context.Context, portfolioID int64) (*PortfolioSummary, error) {
	return s.summaryInternal(ctx, portfolioID)
}

// summaryInternal 私有：只读 + 聚合，不做 user 归属校验。
func (s *PositionService) summaryInternal(ctx context.Context, portfolioID int64) (*PortfolioSummary, error) {
	var rows []model.Position
	if err := s.db.WithContext(ctx).
		Where("portfolio_id = ?", portfolioID).
		Order("ts_code asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("summary:list:%v", err), ErrInternal)
	}
	views := make([]PositionView, 0, len(rows))
	for _, p := range rows {
		views = append(views, s.buildView(ctx, p))
	}
	sum := &PortfolioSummary{
		PortfolioID:    portfolioID,
		PositionCount:  len(views),
		TotalCostBasis: decimal.Zero,
		TotalMarketVal: decimal.Zero,
		TotalUnrealPL:  decimal.Zero,
		Positions:      views,
	}
	for _, p := range views {
		sum.TotalCostBasis = sum.TotalCostBasis.Add(p.CostBasis)
		sum.TotalMarketVal = sum.TotalMarketVal.Add(p.MarketValue)
		sum.TotalUnrealPL = sum.TotalUnrealPL.Add(p.UnrealizedPL)
	}
	if !sum.TotalCostBasis.IsZero() {
		sum.PLPct = sum.TotalUnrealPL.Div(sum.TotalCostBasis).Mul(decimal.NewFromInt(100))
	}
	return sum, nil
}
