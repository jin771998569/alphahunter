package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/shopspring/decimal"
	"gorm.io/gorm"

	"alphahunter/model"
)

// PortfolioService 负责 portfolio（虚拟组合）CRUD。
//
// 一个 user 可以有多个 portfolio（纸面 / 实盘 / 策略分组等）。
// initial_cash 是组合的初始资金，单位元（A 股 2 位小数；decimal 避免 float 精度问题）。
//
// G20.0: paper-trade concept — the G20.2 auto-trade cron writes
// to a per-user "AI 模拟盘" portfolio (IsPaper=true) seeded by
// EnsurePaperPortfolio below. The flag is informational for the
// UI (badge / filter) and a discriminator for the auto-trade
// service to find the right portfolio.
type PortfolioService struct {
	db *gorm.DB
	// G24.4: serialize EnsurePaperPortfolio. The paper-trade dashboard
	// fires summary / win-rate / equity-curve in parallel; each handler
	// calls EnsurePaperPortfolio, and the find-then-insert inside a
	// transaction races under REPEATABLE READ — three simultaneous
	// first-hits seeded three identical ai_paper_trade portfolios.
	// The mutex makes find-or-create single-flight per process.
	seedMu sync.Mutex
}

func NewPortfolioService(db *gorm.DB) *PortfolioService {
	return &PortfolioService{db: db}
}

// PaperPortfolioName is the canonical name the auto-trade
// service uses when seeding a per-user paper portfolio. Fixed
// string (no localization here) so the find-or-create query
// is deterministic. The UI labels the portfolio with a
// localized name (e.g. "📊 AI 模拟盘") derived from the flag,
// not the name field.
const PaperPortfolioName = "ai_paper_trade"

// PaperPortfolioInitialCash is the starting bankroll for a freshly
// seeded paper portfolio. ¥1,000,000 (100 万) is round enough to
// be unambiguous in tests, large enough to support ~10 positions
// at typical A-share prices without immediate cash exhaustion.
// NOT user-configurable in G20.0 — if a different size is needed,
// the user can edit initial_cash via the existing Update API.
var PaperPortfolioInitialCash = decimal.NewFromInt(1_000_000)

// EnsurePaperPortfolio returns the user's paper portfolio (IsPaper=true),
// creating it on first access. Idempotent: safe to call from the
// G20.2 cron on every tick.
//
// Two-step find-or-create in a transaction:
//  1. SELECT WHERE user_id=? AND is_paper=1 LIMIT 1 (the user has
//     exactly one paper portfolio by convention — same as the
//     G7.x "one position per (portfolio, stock)" rule)
//  2. INSERT if not found
//
// Returns the portfolio row. Errors are 500-internal; the caller
// (cron) should log + skip on failure.
func (s *PortfolioService) EnsurePaperPortfolio(ctx context.Context, userID int64) (*model.Portfolio, error) {
	if userID <= 0 {
		return nil, Wrap("EnsurePaperPortfolio:userID<=0", ErrBadRequest)
	}
	// G24.4: single-flight — see the seedMu comment on the struct.
	s.seedMu.Lock()
	defer s.seedMu.Unlock()
	var p model.Portfolio
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		findErr := tx.Where("user_id = ? AND is_paper = ?", userID, true).
			First(&p).Error
		if findErr == nil {
			return nil // found, return as-is
		}
		if !errors.Is(findErr, gorm.ErrRecordNotFound) {
			return Wrap(fmt.Sprintf("EnsurePaperPortfolio:find:%v", findErr), ErrInternal)
		}
		// not found → create
		p = model.Portfolio{
			UserID:      userID,
			Name:        PaperPortfolioName,
			InitialCash: PaperPortfolioInitialCash,
			IsPaper:     true,
		}
		if err := tx.Create(&p).Error; err != nil {
			return Wrap(fmt.Sprintf("EnsurePaperPortfolio:create:%v", err), ErrInternal)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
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
// Delete 删 portfolio + cascade 删其下所有 position。
//
// G7.5 安全修复：之前 model.Position 没设 FK 约束，删 portfolio 不
// 删 position 会留"幽灵 position"（portfolio_id 指向不存在的 portfolio）。
// 现在用 transaction 包裹，position 先删 → portfolio 再删，原子性保证。
// 任何一步失败回滚整个事务，DB 状态保持一致。
//
// 注：G7.5 范围不在 model 加 FK（GORM 迁移现有数据时 FK constraint
// 严格触发问题），仅 service 层做 cascade；后续 G+ 加 transaction 表
// 时一并考虑 model 级 FK。
func (s *PortfolioService) Delete(ctx context.Context, userID, id int64) error {
	// 先校验归属（避免"幽灵 404"）
	if _, err := s.Get(ctx, userID, id); err != nil {
		return err
	}
	// 事务：删 position + 删 portfolio
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 先删 position（cascade）
		posRes := tx.Where("portfolio_id = ?", id).Delete(&model.Position{})
		if posRes.Error != nil {
			return Wrap(fmt.Sprintf("Delete:positions:%v", posRes.Error), ErrInternal)
		}
		// 再删 portfolio
		pfRes := tx.Where("id = ? AND user_id = ?", id, userID).
			Delete(&model.Portfolio{})
		if pfRes.Error != nil {
			return Wrap(fmt.Sprintf("Delete:portfolio:%v", pfRes.Error), ErrInternal)
		}
		if pfRes.RowsAffected == 0 {
			// race condition：Get 已校验但并发删了
			return ErrNotFound
		}
		return nil
	})
	return err
}


// Summary 聚合该 portfolio 的持仓快照 + 当前市值 + 盈亏。
//
// 留作 G7.4 实现（需要 join realtime_quote 算 P&L）。
func (s *PortfolioService) Summary(ctx context.Context, userID, id int64) (any, error) {
	// G7.3 stub: G7.4 在这里实现
	return nil, errors.New("G7.3 stub: summary implemented in G7.4")
}
