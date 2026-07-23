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

// TransactionService 负责 buy / sell 交易流 + realized P&L 计算。
//
// G7.6 关键设计：
//   - 每次 buy / sell 写一条 position_transaction（immutable log）
//   - buy  → position.shares += qty, avg_cost 用 volume-weighted 重算
//   - sell → position.shares -= qty, realized_pl = (sell_price - avg_cost) * qty - fee
//            avg_cost 不变（cost basis 保留，方便后续跨 sell 段算 P&L）
//   - 整体走事务：transaction insert + position update 原子
//
// realized P&L 是按 sell 时的 avg_cost 算的（不更新 avg_cost），后续
// sell 算的 realized 用新 shares 段对应的旧 avg_cost（仍是 sell 时的
// avg_cost，因为 sell 不改 avg_cost）。
type TransactionService struct {
	db *gorm.DB
}

func NewTransactionService(db *gorm.DB) *TransactionService {
	return &TransactionService{db: db}
}

// RecordRequest / RecordResult —— 录一笔 buy / sell。
//
// G20.0: Source / SourcePickID added so the G20.2 auto-trade
// cron can stamp trades with their origin ('auto_ai_pick' +
// ai_pick.id). User-typed trades (via REST API) leave
// Source='manual' / SourcePickID=nil — RecordRequest.Source
// defaults to 'manual' when empty.
type RecordRequest struct {
	TSCode       string
	Action       string // "buy" or "sell"
	Shares       int
	Price        decimal.Decimal
	Fee          decimal.Decimal
	TransDate    time.Time
	Note         string
	Source       string  // "manual" (default) / "auto_ai_pick" / future
	SourcePickID *int64  // ai_pick.id when Source = "auto_ai_pick"
}

type RecordResult struct {
	ID            int64
	NewShares     int
	NewAvgCost    decimal.Decimal
	RealizedPL    decimal.Decimal // 仅 sell 时返
	TransactionID int64
}

// Record 录一笔交易（buy / sell），更新对应 position。
//
// 返回 (result, error)。buy 时 RealizedPL = 0；sell 时 RealizedPL = (price - avg_cost) * shares - fee。
func (s *TransactionService) Record(ctx context.Context, userID, portfolioID int64, req RecordRequest) (*RecordResult, error) {
	// 校验
	tsCode := strings.ToUpper(strings.TrimSpace(req.TSCode))
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	if action != "buy" && action != "sell" {
		return nil, Wrap("action:not-buy-or-sell", ErrBadRequest)
	}
	if req.Shares <= 0 {
		return nil, ErrBadRequest
	}
	if req.Price.IsNegative() {
		return nil, ErrBadRequest
	}
	if req.Fee.IsNegative() {
		return nil, ErrBadRequest
	}
	if req.TransDate.IsZero() {
		req.TransDate = time.Now()
	}
	// G20.0: default Source = 'manual' for backward compat with
	// G7.6 REST callers that don't set it. Whitespace-trim to
	// avoid 'manual ' / ' auto_ai_pick' sneaking in via hand-built
	// requests; unknown values are still allowed (column is
	// unconstrained string) so future 'auto_fundamental' etc. don't
	// need a service code change — just write the new string.
	source := strings.ToLower(strings.TrimSpace(req.Source))
	if source == "" {
		source = "manual"
	}
	req.Source = source

	// portfolio 归属校验（防越权）
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}

	// 事务：插 transaction + 改 position
	var result RecordResult
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. 找/建 position
		var pos model.Position
		findErr := tx.Where("portfolio_id = ? AND ts_code = ?", portfolioID, tsCode).
			First(&pos).Error

		if errors.Is(findErr, gorm.ErrRecordNotFound) {
			// buy 第一笔需要 create
			if action != "buy" {
				return Wrap(fmt.Sprintf("Record:sell-no-position:%s", tsCode), ErrBadRequest)
			}
			// fee 摊到 avg_cost：avg_cost = price + fee/shares
			avgCost := req.Price.Add(req.Fee.Div(decimal.NewFromInt(int64(req.Shares))))
			pos = model.Position{
				PortfolioID: portfolioID,
				TSCode:      tsCode,
				Shares:      req.Shares,
				AvgCost:     avgCost,
				OpenDate:    &req.TransDate,
			}
			if err := tx.Create(&pos).Error; err != nil {
				return Wrap(fmt.Sprintf("Record:create:%v", err), ErrInternal)
			}
		} else if findErr != nil {
			return Wrap(fmt.Sprintf("Record:find:%v", findErr), ErrInternal)
		} else {
			// 已有 position
			if action == "sell" {
				if pos.Shares < req.Shares {
					return Wrap(fmt.Sprintf("Record:oversell:%d<%d", pos.Shares, req.Shares), ErrBadRequest)
				}
				// realized = (price - avg_cost) * sold - fee
				// 简化（fee 不摊到 realized per share，扣总额）:
				// realized = (price - avg_cost) * sold_shares - fee
				gain := req.Price.Sub(pos.AvgCost).Mul(decimal.NewFromInt(int64(req.Shares)))
				result.RealizedPL = gain.Sub(req.Fee)
				pos.Shares -= req.Shares
				// avg_cost 不变（cost basis 保留）
			} else {
				// buy 追加：new avg_cost = (old * old_cost + new * new_effective_price) / new_total
				// new_effective_price = price + fee / new_shares
				oldShares := decimal.NewFromInt(int64(pos.Shares))
				oldCost := pos.AvgCost.Mul(oldShares)
				newShares := decimal.NewFromInt(int64(req.Shares))
				newFeePerShare := req.Fee.Div(newShares)
				newEffPrice := req.Price.Add(newFeePerShare)
				newCost := newEffPrice.Mul(newShares)
				totalShares := oldShares.Add(newShares)
				pos.AvgCost = oldCost.Add(newCost).Div(totalShares)
				pos.Shares += req.Shares
			}
			if err := tx.Save(&pos).Error; err != nil {
				return Wrap(fmt.Sprintf("Record:save:%v", err), ErrInternal)
			}
		}

		// 2. 插 transaction log
		trans := &model.PositionTransaction{
			PortfolioID:  portfolioID,
			TSCode:       tsCode,
			Action:       action,
			Shares:       req.Shares,
			Price:        req.Price,
			Fee:          req.Fee,
			TransDate:    req.TransDate,
			Source:       req.Source,
			SourcePickID: req.SourcePickID,
		}
		if n := strings.TrimSpace(req.Note); n != "" {
			trans.Note = &n
		}
		if err := tx.Create(trans).Error; err != nil {
			return Wrap(fmt.Sprintf("Record:insert-trans:%v", err), ErrInternal)
		}

		result.NewShares = pos.Shares
		result.NewAvgCost = pos.AvgCost
		result.TransactionID = trans.ID
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// portfolioBelongsToUser 校验 portfolio 归属。
func (s *TransactionService) portfolioBelongsToUser(ctx context.Context, userID, portfolioID int64) (bool, error) {
	var count int64
	if err := s.db.WithContext(ctx).Model(&model.Portfolio{}).
		Where("id = ? AND user_id = ?", portfolioID, userID).
		Count(&count).Error; err != nil {
		return false, Wrap(fmt.Sprintf("portfolioBelongsToUser:%v", err), ErrInternal)
	}
	return count > 0, nil
}

// TransactionView 交易视图（response 端用，含 realized_pl_per_sell）。
type TransactionView struct {
	ID             int64           `json:"id"`
	PortfolioID    int64           `json:"portfolio_id"`
	TSCode         string          `json:"ts_code"`
	Action         string          `json:"action"`
	Shares         int             `json:"shares"`
	Price          decimal.Decimal `json:"price"`
	Fee            decimal.Decimal `json:"fee"`
	TransDate      time.Time       `json:"trans_date"`
	Note           *string         `json:"note,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	// RealizedPL 仅 sell 时返：(price - position.avg_cost_at_sell) * shares - fee
	// buy 返 0
	RealizedPL     decimal.Decimal `json:"realized_pl"`
	// AvgCostAtSell 仅 sell 时返：sell 时刻 position 的 avg_cost
	// （用于前端 / 报表展示）
	AvgCostAtSell  decimal.Decimal `json:"avg_cost_at_sell,omitempty"`
}

// List 列出该 portfolio 全部 transaction，按 trans_date 倒序。
func (s *TransactionService) List(ctx context.Context, userID, portfolioID int64) ([]TransactionView, error) {
	owns, err := s.portfolioBelongsToUser(ctx, userID, portfolioID)
	if err != nil {
		return nil, err
	}
	if !owns {
		return nil, ErrNotFound
	}

	// 拉 transactions（按时间倒序）
	var rows []model.PositionTransaction
	if err := s.db.WithContext(ctx).
		Where("portfolio_id = ?", portfolioID).
		Order("trans_date desc, id desc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("List:%v", err), ErrInternal)
	}

	// 计算每笔 sell 的 realized P&L（按 sell 时刻的 avg_cost）
	// 实现：模拟历史播放 — 用 transactions 列表（按时间正序），
	// 跟踪每 (ts_code) 的 running avg_cost，sell 时取当时的 avg_cost
	avgAt := s.computeAvgCostHistory(ctx, portfolioID, rows)

	views := make([]TransactionView, 0, len(rows))
	for _, t := range rows {
		v := TransactionView{
			ID:          t.ID,
			PortfolioID: t.PortfolioID,
			TSCode:      t.TSCode,
			Action:      t.Action,
			Shares:      t.Shares,
			Price:       t.Price,
			Fee:         t.Fee,
			TransDate:   t.TransDate,
			Note:        t.Note,
			CreatedAt:   t.CreatedAt,
			RealizedPL:  decimal.Zero,
		}
		if t.Action == "sell" {
			key := positionKey{
				portfolioID: t.PortfolioID,
				tsCode:      t.TSCode,
				transDate:   t.TransDate,
			}
			avg, ok := avgAt[key]
			if ok {
				gain := t.Price.Sub(avg).Mul(decimal.NewFromInt(int64(t.Shares)))
				v.RealizedPL = gain.Sub(t.Fee)
				v.AvgCostAtSell = avg
			}
		}
		views = append(views, v)
	}
	return views, nil
}

// positionKey 唯一标识 (portfolio, ts_code, 时刻) — 用作 avgAt map key。
type positionKey struct {
	portfolioID int64
	tsCode      string
	transDate   time.Time
}

// computeAvgCostHistory 模拟历史播放，按时间正序遍历所有 transactions，
// 维护每 (ts_code) 的 running shares + avg_cost，
// 返回 sell 时刻的 (portfolio, ts_code, trans_date) → avg_cost。
//
// 注意：rows 已按 trans_date desc 排序，先 reverse 成正序。
func (s *TransactionService) computeAvgCostHistory(
	ctx context.Context, portfolioID int64, rows []model.PositionTransaction,
) map[positionKey]decimal.Decimal {
	type state struct {
		shares int
		avg    decimal.Decimal
	}
	running := map[string]*state{} // tsCode → state

	// reverse rows 成正序
	rev := make([]model.PositionTransaction, len(rows))
	for i, t := range rows {
		rev[len(rows)-1-i] = t
	}

	avgAt := map[positionKey]decimal.Decimal{}

	for _, t := range rev {
		st := running[t.TSCode]
		if st == nil {
			st = &state{shares: 0, avg: decimal.Zero}
			running[t.TSCode] = st
		}

		if t.Action == "buy" {
			if st.shares == 0 {
				avg := t.Price.Add(t.Fee.Div(decimal.NewFromInt(int64(t.Shares))))
				st.avg = avg
			} else {
				oldShares := decimal.NewFromInt(int64(st.shares))
				oldCost := st.avg.Mul(oldShares)
				newShares := decimal.NewFromInt(int64(t.Shares))
				newFeePerShare := t.Fee.Div(newShares)
				newEffPrice := t.Price.Add(newFeePerShare)
				newCost := newEffPrice.Mul(newShares)
				totalShares := oldShares.Add(newShares)
				st.avg = oldCost.Add(newCost).Div(totalShares)
			}
			st.shares += t.Shares
		} else {
			// sell：记录 sell 时刻的 avg_cost（playback 视角）
			key := positionKey{
				portfolioID: t.PortfolioID,
				tsCode:      t.TSCode,
				transDate:   t.TransDate,
			}
			avgAt[key] = st.avg
			// shares 减，avg_cost 不变
			if st.shares >= t.Shares {
				st.shares -= t.Shares
			} else {
				// 不应该发生（Record 时已校验），但 playback 容错
				st.shares = 0
			}
		}
	}
	_ = ctx // unused for now (could be useful if computing live)
	return avgAt
}
