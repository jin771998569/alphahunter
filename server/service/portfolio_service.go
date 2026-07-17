package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"alphahunter/model"
)

// PortfolioService 负责 portfolio（虚拟组合）CRUD。
//
// 一个 user 可以有多个 portfolio（纸面 / 实盘 / 策略分组等）。
// initial_cash 是组合的初始资金，单位元（A 股 2 位小数；decimal 避免 float 精度问题）。
type PortfolioService struct {
	db *gorm.DB
}

func NewPortfolioService(db *gorm.DB) *PortfolioService {
	return &PortfolioService{db: db}
}

// List 当前 user 的全部 portfolio，按 id 升序（创建时间）。
func (s *PortfolioService) List(ctx context.Context, userID int64) ([]model.Portfolio, error) {
	var rows []model.Portfolio
	if err := s.db.WithContext(ctx).
		Where("user_id = ?", userID).
		Order("id asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("List:%v", err), ErrInternal)
	}
	return rows, nil
}

// CreateRequest / CreateResult —— 新建 portfolio。
type CreateRequest struct {
	Name        string
	InitialCash decimal.Decimal
}

type CreateResult struct {
	ID int64
}

// Create 新建 portfolio。
//
// 校验：name 必填且 1-64 字符；initial_cash 必须 ≥ 0。
func (s *PortfolioService) Create(ctx context.Context, userID int64, req CreateRequest) (*CreateResult, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		return nil, ErrBadRequest
	}
	if req.InitialCash.IsNegative() {
		return nil, ErrBadRequest
	}
	row := &model.Portfolio{
		UserID:      userID,
		Name:        name,
		InitialCash: req.InitialCash,
	}
	if err := s.db.WithContext(ctx).Create(row).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("Create:%v", err), ErrInternal)
	}
	return &CreateResult{ID: row.ID}, nil
}

// Get 取单条 portfolio（按 id，校验归属）。
func (s *PortfolioService) Get(ctx context.Context, userID, id int64) (*model.Portfolio, error) {
	var p model.Portfolio
	if err := s.db.WithContext(ctx).
		Where("id = ? AND user_id = ?", id, userID).
		First(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, ErrNotFound
		}
		return nil, Wrap(fmt.Sprintf("Get:%v", err), ErrInternal)
	}
	return &p, nil
}

// UpdateRequest / Update —— 改 name + initial_cash。
//
// 注意：改 initial_cash 是\"重新设置基准\"语义，会让该 portfolio 的
// 已实现盈亏计算失真（前端在计算\"总盈亏 = 当前持仓市值 + 历史交易
// realized - initial_cash\"时可能反向）。G7.3 范围：允许改（owner
// 改初始资金用），后续 G7.4 加 realized P&L 跟踪时再考虑 lock。
type UpdateRequest struct {
	Name        string
	InitialCash decimal.Decimal
}

func (s *PortfolioService) Update(ctx context.Context, userID, id int64, req UpdateRequest) error {
	name := strings.TrimSpace(req.Name)
	if name == "" || len(name) > 64 {
		return ErrBadRequest
	}
	if req.InitialCash.IsNegative() {
		return ErrBadRequest
	}
	res := s.db.WithContext(ctx).Model(&model.Portfolio{}).
		Where("id = ? AND user_id = ?", id, userID).
		Updates(map[string]any{
			"name":         name,
			"initial_cash": req.InitialCash,
		})
	if res.Error != nil {
		return Wrap(fmt.Sprintf("Update:%v", res.Error), ErrInternal)
	}
	if res.RowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// Delete 删 portfolio（cascade 删 position 走 GORM FK 约束或外层实现）。
//
// 当前 model.Position 没设外键，删 portfolio 不自动删 position。
// 调用方需要先删 position 或显式接受\"幽灵 position\"——G7.3 范围
// 不做 cascade，handler 层在 Delete 之前先 RemoveAllPositions。
func (s *PortfolioService) Delete(ctx context.Context, userID, id int64) error {
	// 先校验归属（避免\"幽灵 404\"）
	if _, err := s.Get(ctx, userID, id); err != nil {
		return err
	}
	// 删 portfolio
	res := s.db.WithContext(ctx).Where("id = ? AND user_id = ?", id, userID).
		Delete(&model.Portfolio{})
	if res.Error != nil {
		return Wrap(fmt.Sprintf("Delete:%v", res.Error), ErrInternal)
	}
	return nil
}

// Summary 聚合该 portfolio 的持仓快照 + 当前市值 + 盈亏。
//
// 留作 G7.4 实现（需要 join realtime_quote 算 P&L）。
func (s *PortfolioService) Summary(ctx context.Context, userID, id int64) (any, error) {
	// G7.3 stub: G7.4 在这里实现
	return nil, errors.New("G7.3 stub: summary implemented in G7.4")
}
