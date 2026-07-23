package model

import (
	"database/sql"
	"time"

	"github.com/shopspring/decimal"
)

// User mirrors the `user` table (6 columns).
//
// Standard login model. Username and email are unique. password_hash
// stores bcrypt or argon2 hash (never plaintext).
type User struct {
	ID           int64     `gorm:"column:id;primaryKey;autoIncrement"                       json:"id"`
	Username     string    `gorm:"column:username;size:32;uniqueIndex;not null"            json:"username"`
	Email        *string   `gorm:"column:email;size:128;uniqueIndex"                        json:"email,omitempty"`
	PasswordHash string    `gorm:"column:password_hash;size:255;not null"                   json:"-"`
	IsActive     int       `gorm:"column:is_active;not null;default:1"                      json:"is_active"`
	CreatedAt    time.Time `gorm:"column:created_at;autoCreateTime"                         json:"created_at"`
}

func (User) TableName() string { return "user" }

// Watchlist mirrors the `watchlist` table (7 columns).
//
// Per-user stock watchlist with optional grouping (`group_name`) and
// free-form note. Composite unique on (user_id, ts_code) — one entry
// per (user, stock) pair. Indexed by user_id alone since the common
// query is "give me this user's watchlist".
//
// G7.2: composite unique constraint added to enforce idempotency at
// the DB level. Service also checks for ErrConflict on duplicate Add.
type Watchlist struct {
	ID        int64     `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	UserID    int64     `gorm:"column:user_id;not null;uniqueIndex:uk_wl_user_code,priority:1;index:idx_wl_user"      json:"user_id"`
	TSCode    string    `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_wl_user_code,priority:2"                 json:"ts_code"`
	GroupName string    `gorm:"column:group_name;size:32;not null"                                                      json:"group_name"`
	SortOrder int       `gorm:"column:sort_order;not null;default:0"                                                    json:"sort_order"`
	Note      *string   `gorm:"column:note;size:255"                                                                    json:"note,omitempty"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime"                                                       json:"created_at"`
}

func (Watchlist) TableName() string { return "watchlist" }

// Portfolio mirrors the `portfolio` table (6 columns).
//
// A user can have multiple portfolios (paper-trade, real-trade, etc.).
// `initial_cash` is the starting bankroll.
//
// G20.0: `is_paper` (bool, default 0) marks a portfolio as the
// "AI 模拟盘" — auto-created on first access by an auto-trade job
// (G20.2), receives transactions sourced from ai_pick signals
// (see position_transaction.source / source_pick_id). The UI
// identifies paper portfolios by the flag; the auto-trade service
// uses it to find-or-create the right portfolio per user.
//
// Composite unique on (user_id, name) is a soft convention enforced
// at the service layer (G7.3 AddPortfolio checks ErrConflict on dup).
// Not a DB-level constraint so users can have multiple "real" portfolios
// with similar names if they really want.
type Portfolio struct {
	ID          int64           `gorm:"column:id;primaryKey;autoIncrement"                  json:"id"`
	UserID      int64           `gorm:"column:user_id;not null;index:idx_port_user"          json:"user_id"`
	Name        string          `gorm:"column:name;size:64;not null"                        json:"name"`
	InitialCash decimal.Decimal `gorm:"column:initial_cash;type:decimal(20,4);not null"     json:"initial_cash"`
	IsPaper     bool            `gorm:"column:is_paper;not null;default:0"                  json:"is_paper"`
	CreatedAt   time.Time       `gorm:"column:created_at;autoCreateTime"                    json:"created_at"`
}

func (Portfolio) TableName() string { return "portfolio" }

// Position mirrors the `position` table (6 columns).
//
// A holding within a portfolio. `avg_cost` is volume-weighted average.
// Composite unique on (portfolio_id, ts_code) — one position per stock
// per portfolio.
type Position struct {
	ID          int64           `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	PortfolioID int64           `gorm:"column:portfolio_id;not null;uniqueIndex:uk_pos_port_code,priority:1"                   json:"portfolio_id"`
	TSCode      string          `gorm:"column:ts_code;size:16;not null;uniqueIndex:uk_pos_port_code,priority:2"                 json:"ts_code"`
	Shares      int             `gorm:"column:shares;not null"                                                                   json:"shares"`
	AvgCost     decimal.Decimal `gorm:"column:avg_cost;type:decimal(12,4);not null"                                              json:"avg_cost"`
	OpenDate    *time.Time      `gorm:"column:open_date;type:date"                                                              json:"open_date,omitempty"`
}

func (Position) TableName() string { return "position" }

// PositionTransaction mirrors the `position_transaction` table.
//
// G7.6：每笔 buy / sell 交易一条记录（immutable log）。
// buy  → shares += qty, avg_cost 用 volume-weighted average 重算
// sell → shares -= qty, realized_pl += (sell_price - avg_cost) * qty
//        avg_cost 不变（cost basis 保持，方便后续跨 sell 段算）
// composite index (portfolio_id, ts_code, trans_date) for
// "give me transactions for (portfolio, stock) chronologically" query。
//
// G20.0: `source` (string, default 'manual') marks the trade
// origin — 'manual' for user-typed trades, 'auto_ai_pick' for
// trades written by the G20.2 auto-trade cron from ai_pick
// signals. `source_pick_id` (nullable) is the ai_pick.id that
// triggered the trade (NULL for manual trades). This lets the
// UI / analyst correlate "this trade came from this LLM signal"
// for win-rate analysis ("how often do LLM buy signals actually
// make money N days later?"). Indexed on (source, trans_date)
// for "all auto-trades in window X" query — the analyst path.
type PositionTransaction struct {
	ID           int64           `gorm:"column:id;primaryKey;autoIncrement"                                                       json:"id"`
	PortfolioID  int64           `gorm:"column:portfolio_id;not null;index:idx_pt_port_code_date,priority:1"                   json:"portfolio_id"`
	TSCode       string          `gorm:"column:ts_code;size:16;not null;index:idx_pt_port_code_date,priority:2"                 json:"ts_code"`
	Action       string          `gorm:"column:action;size:8;not null"                                                          json:"action"` // "buy" or "sell"
	Shares       int             `gorm:"column:shares;not null"                                                                   json:"shares"`
	Price        decimal.Decimal `gorm:"column:price;type:decimal(12,4);not null"                                                json:"price"`
	Fee          decimal.Decimal `gorm:"column:fee;type:decimal(12,4);not null;default:0"                                       json:"fee"`
	TransDate    time.Time       `gorm:"column:trans_date;not null;index:idx_pt_port_code_date,priority:3;index:idx_pt_source_date,priority:2" json:"trans_date"`
	Source       string          `gorm:"column:source;size:16;not null;default:'manual';index:idx_pt_source_date,priority:1"    json:"source"`
	SourcePickID *int64          `gorm:"column:source_pick_id"                                                                   json:"source_pick_id,omitempty"`
	Note         *string         `gorm:"column:note;size:255"                                                                    json:"note,omitempty"`
	CreatedAt    time.Time       `gorm:"column:created_at;autoCreateTime"                                                       json:"created_at"`
}

func (PositionTransaction) TableName() string { return "position_transaction" }

// PortfolioSnapshot mirrors the `portfolio_snapshot` table (G7.7).
//
// One row per (portfolio, snapshot_date) — daily point-in-time
// aggregate of a portfolio's market value, cost basis, and unrealized
// P&L. Driven by the daily snapshot job (jobs.SnapshotDaily) which
// fans out per portfolio after the trading day settles (16:30 Asia/
// Shanghai, after kline_sync).
//
// Why a separate table instead of replaying transaction history:
//  - yield curve on PortfolioView needs cheap "value on date D" lookups
//    (SELECT * FROM portfolio_snapshot WHERE portfolio_id=? AND
//     snapshot_date BETWEEN ? AND ? ORDER BY snapshot_date)
//  - replaying transactions against an in-memory position model is
//    O(N transactions) per chart render; reading 250 points from
//    snapshot is O(1)
//  - the user can open the chart long after the positions have been
//    mutated (sold off, restocked) and still see historical value
//
// Composite unique (portfolio_id, snapshot_date) makes the daily job
// idempotent — re-running for the same day ON CONFLICT DO UPDATE
// overwrites the row with fresh data (e.g. late quote sync).
//
// No FK to portfolio: matches G7's user-domain convention (G7.5
// comment) where cascades live in the service layer.
type PortfolioSnapshot struct {
	ID                int64           `gorm:"column:id;primaryKey;autoIncrement"                                                  json:"id"`
	PortfolioID       int64           `gorm:"column:portfolio_id;not null;uniqueIndex:uk_ps_port_date,priority:1"              json:"portfolio_id"`
	SnapshotDate      time.Time       `gorm:"column:snapshot_date;not null;uniqueIndex:uk_ps_port_date,priority:2"              json:"snapshot_date"` // date-only (00:00:00 UTC)
	PositionCount     int             `gorm:"column:position_count;not null;default:0"                                           json:"position_count"`
	TotalCostBasis    decimal.Decimal `gorm:"column:total_cost_basis;type:decimal(20,4);not null;default:0"                    json:"total_cost_basis"`
	TotalMarketValue  decimal.Decimal `gorm:"column:total_market_value;type:decimal(20,4);not null;default:0"                  json:"total_market_value"`
	TotalUnrealizedPL decimal.Decimal `gorm:"column:total_unrealized_pl;type:decimal(20,4);not null;default:0"                 json:"total_unrealized_pl"`
	PLPct             decimal.Decimal `gorm:"column:pl_pct;type:decimal(10,4);not null;default:0"                              json:"pl_pct"`
	CreatedAt         time.Time       `gorm:"column:created_at;autoCreateTime"                                                  json:"created_at"`
}

func (PortfolioSnapshot) TableName() string { return "portfolio_snapshot" }

// JobLog mirrors the `job_log` table (7 columns).
//
// One row per scheduled-job execution. `status` is one of
// "running" / "success" / "failed". Composite index on
// (job_name, started_at) for "give me recent runs of job X" queries.
// Created in Phase 1 alembic, used by Phase G3 scheduler.
type JobLog struct {
	ID              int            `gorm:"column:id;primaryKey;autoIncrement"                                                  json:"id"`
	JobName         string         `gorm:"column:job_name;size:64;not null;index:idx_jl_job_time,priority:1"                 json:"job_name"`
	Status          string         `gorm:"column:status;size:16;not null"                                                      json:"status"`
	StartedAt       time.Time      `gorm:"column:started_at;not null;index:idx_jl_job_time,priority:2"                       json:"started_at"`
	FinishedAt      *time.Time     `gorm:"column:finished_at"                                                                  json:"finished_at,omitempty"`
	RecordsAffected int            `gorm:"column:records_affected;not null;default:0"                                         json:"records_affected"`
	ErrorMessage    sql.NullString `gorm:"column:error_message;type:text"                                                       json:"error_message,omitempty"`
}

func (JobLog) TableName() string { return "job_log" }