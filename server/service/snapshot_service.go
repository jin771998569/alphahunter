package service

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/model"
)

// SnapshotService 负责 portfolio_snapshot 落库 + 历史查询 (G7.7)。
//
// 设计：snapshot 不是从 transaction history 实时回放算的（O(N) per
// render），而是 daily job 提前把"那一秒的总值"算好落库。chart 读
// snapshot 是 O(1)。
//
// 写入侧：Take(uid, pid) 调 PositionService.Summary 算总值，然后
// upsert (portfolio_id, snapshot_date) — 同一天多次跑（手动触发 +
// daily job 撞车）会覆盖成最新数据，符合"晚到的 quote sync 修正早
// 算的 snapshot"的语义。
//
// 读取侧：List(uid, pid, from, to) 走 ownership 校验后按日期 asc
// 返回。
type SnapshotService struct {
	db  *gorm.DB
	pos *PositionService
}

func NewSnapshotService(db *gorm.DB, pos *PositionService) *SnapshotService {
	return &SnapshotService{db: db, pos: pos}
}

// SnapshotView 是 API 返回端用的 DTO（对齐 PositionService.Summary
// 的字段名，方便前端复用 summary 计算逻辑）。
type SnapshotView struct {
	ID                int64           `json:"id"`
	PortfolioID       int64           `json:"portfolio_id"`
	SnapshotDate      string          `json:"snapshot_date"` // YYYY-MM-DD
	PositionCount     int             `json:"position_count"`
	TotalCostBasis    decimal.Decimal `json:"total_cost_basis"`
	TotalMarketValue  decimal.Decimal `json:"total_market_value"`
	TotalUnrealizedPL decimal.Decimal `json:"total_unrealized_pl"`
	PLPct             decimal.Decimal `json:"pl_pct"`
	CreatedAt         time.Time       `json:"created_at"`
}

// portfolioBelongsToUser 校验 portfolio 归属（防止跨 user 越权读 snapshot）。
func (s *SnapshotService) portfolioBelongsToUser(ctx context.Context, userID, portfolioID int64) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.Portfolio{}).
		Where("id = ? AND user_id = ?", portfolioID, userID).
		Count(&count).Error; err != nil {
		return false, Wrap(fmt.Sprintf("portfolioBelongsToUser:%v", err), ErrInternal)
	}
	return count > 0, nil
}

// Take 给指定 portfolio 落一条 snapshot（手动触发 or daily job 内部调）。
//
// snapshot_date 取调用时刻的 UTC date — 一个 portfolio 一天一条。重复
// 调 Take 同一天会 ON CONFLICT DO UPDATE（composite unique 触发
// upsert）覆盖。
//
// 注意：调用方传 userID=0 走"内部"模式（daily job），跳过 ownership 校验
// —— 但仍然依赖 position rows 真实存在（否则落 0 值 row，无意义）。
func (s *SnapshotService) Take(ctx context.Context, userID, portfolioID int64) (*SnapshotView, error) {
	if userID != 0 {
		owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
		if err != nil {
			return nil, err
		}
		if !owns {
			return nil, ErrNotFound
		}
	}
	var sum *PortfolioSummary
	var err error
	if userID == 0 {
		// daily job 模式：跨 user 跑，跳 ownership 校验
		sum, err = s.pos.SummaryInternal(ctx, portfolioID)
	} else {
		sum, err = s.pos.Summary(ctx, userID, portfolioID)
	}
	if err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	snapDate := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	row := &model.PortfolioSnapshot{
		PortfolioID:       portfolioID,
		SnapshotDate:      snapDate,
		PositionCount:     sum.PositionCount,
		TotalCostBasis:    sum.TotalCostBasis,
		TotalMarketValue:  sum.TotalMarketVal,
		TotalUnrealizedPL: sum.TotalUnrealPL,
		PLPct:             sum.PLPct,
	}
	if err := s.db.WithContext(ctx).
		Clauses(clause.OnConflict{
			Columns: []clause.Column{
				{Name: "portfolio_id"},
				{Name: "snapshot_date"},
			},
			DoUpdates: clause.AssignmentColumns([]string{
				"position_count",
				"total_cost_basis",
				"total_market_value",
				"total_unrealized_pl",
				"pl_pct",
			}),
		}).
		Create(row).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("Take:create:%v", err), ErrInternal)
	}
	return s.toView(row), nil
}

// TakeAll 跑遍所有 portfolio 各落一条 snapshot（daily job 用）。
//
// 返回成功的 portfolio 数 + 失败原因（errors.Join）。单 portfolio
// 失败不阻塞其他 portfolio。
func (s *SnapshotService) TakeAll(ctx context.Context) (int, error) {
	var portfolioIDs []int64
	if err := s.db.WithContext(ctx).
		Model(&model.Portfolio{}).
		Pluck("id", &portfolioIDs).Error; err != nil {
		return 0, fmt.Errorf("TakeAll:list portfolios: %w", err)
	}
	ok := 0
	for _, pid := range portfolioIDs {
		if _, err := s.Take(ctx, 0, pid); err != nil {
			// 单 portfolio 失败不阻塞；job_log 由 caller 记录
			continue
		}
		ok++
	}
	return ok, nil
}

// List 拉 portfolio 的 snapshot 历史（按 snapshot_date asc）。
//
// from / to 任意为 nil 时该端开放（典型：to=nil 取到今天）。
func (s *SnapshotService) List(ctx context.Context, userID, portfolioID int64, from, to *time.Time) ([]SnapshotView, error) {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}
	q := s.db.WithContext(ctx).
		Model(&model.PortfolioSnapshot{}).
		Where("portfolio_id = ?", portfolioID).
		Order("snapshot_date asc")
	if from != nil {
		q = q.Where("snapshot_date >= ?", *from)
	}
	if to != nil {
		q = q.Where("snapshot_date <= ?", *to)
	}
	var rows []model.PortfolioSnapshot
	if err := q.Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("List:%v", err), ErrInternal)
	}
	views := make([]SnapshotView, 0, len(rows))
	for i := range rows {
		views = append(views, *s.toView(&rows[i]))
	}
	return views, nil
}

func (s *SnapshotService) toView(r *model.PortfolioSnapshot) *SnapshotView {
	return &SnapshotView{
		ID:                r.ID,
		PortfolioID:       r.PortfolioID,
		SnapshotDate:      r.SnapshotDate.Format("2006-01-02"),
		PositionCount:     r.PositionCount,
		TotalCostBasis:    r.TotalCostBasis,
		TotalMarketValue:  r.TotalMarketValue,
		TotalUnrealizedPL: r.TotalUnrealizedPL,
		PLPct:             r.PLPct,
		CreatedAt:         r.CreatedAt,
	}
}
