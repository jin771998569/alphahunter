package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// DecisionDashboard is the structured output the LLM is asked to
// produce for a single analysis. Shape mirrors the reference project
// (ZhuLinsen/daily_stock_analysis) so owners familiar with that
// dashboard can read ours the same way:
//
//	Score            0-100  →  "operationalize" the analyst's gut feel
//	Action           buy/hold/sell  →  traffic light for non-readers
//	Trend            bull/bear/sideways  →  chart-level label
//	Confidence       0-1    →  low / medium / high
//	Summary          1-2 sentence headline (markdown ok)
//	KeyPoints        bullets driving the call
//	Risks            threats (each with severity 1-5)
//	Catalysts        positive drivers (each with magnitude 1-5)
//	ActionChecklist  ops steps the owner should run before pulling the trigger
//	Reasoning        longer-form (markdown ok) — shown in the report viewer
//
// All slices are omitempty so the LLM can omit fields it has no
// opinion on without breaking the schema.
type DecisionDashboard struct {
	Score           int            `json:"score"             example:"75"`
	Action          string         `json:"action"            example:"buy"`
	Trend           string         `json:"trend"             example:"bull"`
	Confidence      float64        `json:"confidence"        example:"0.72"`
	Summary         string         `json:"summary"`
	KeyPoints       []string       `json:"key_points,omitempty"`
	Risks           []Risk         `json:"risks,omitempty"`
	Catalysts       []Catalyst     `json:"catalysts,omitempty"`
	ActionChecklist []ActionItem   `json:"action_checklist,omitempty"`
	Reasoning       string         `json:"reasoning,omitempty"`
}

// Risk is a downside scenario the LLM wants to flag.
type Risk struct {
	Title    string `json:"title"`
	Detail   string `json:"detail,omitempty"`
	Severity int    `json:"severity" example:"3"` // 1-5
}

// Catalyst is an upside driver.
type Catalyst struct {
	Title     string `json:"title"`
	Detail    string `json:"detail,omitempty"`
	Magnitude int    `json:"magnitude" example:"3"` // 1-5
}

// ActionItem is one concrete step the human should take.
//
//	Kind     buy / sell / hold / watch / research
//	Priority 1-5 (5 = do today, 1 = when you have time)
type ActionItem struct {
	Kind     string `json:"kind"     example:"watch"`
	Detail   string `json:"detail"`
	Priority int    `json:"priority" example:"3"`
}

// AnalysisReport is the persisted form of one analysis run. The LLM's
// raw output is stored verbatim in RawResponse (for debugging /
// re-parsing later) and the parsed DecisionDashboard lives alongside
// in Dashboard. Score / Action / Trend are duplicated as plain
// columns for fast filtering / sorting without parsing JSON every time.
//
// Status tracks the lifecycle:
//
//	pending  — row created, LLM call queued
//	running  — LLM call in flight
//	success  — Dashboard parsed, ready to view
//	failed   — LLM error or parse failure; ErrMessage has reason
type AnalysisReport struct {
	ID           uint64          `gorm:"column:id;primaryKey;autoIncrement"                        json:"id"`
	TSCode       string          `gorm:"column:ts_code;size:16;not null;index:idx_ar_code_asof,priority:1" json:"ts_code"`
	AsOf         time.Time       `gorm:"column:as_of;not null;index:idx_ar_code_asof,priority:2"          json:"as_of"`
	Provider     string          `gorm:"column:provider;size:64"                                      json:"provider"`
	Model        string          `gorm:"column:model;size:128"                                       json:"model"`
	Status       string          `gorm:"column:status;size:16;not null;default:'pending'"           json:"status"`
	Score        int             `gorm:"column:score;default:0"                                      json:"score"`
	Action       string          `gorm:"column:action;size:16"                                       json:"action,omitempty"`
	Trend        string          `gorm:"column:trend;size:16"                                        json:"trend,omitempty"`
	Confidence   decimal.NullDecimal `gorm:"column:confidence;type:decimal(4,2)"                     json:"confidence,omitempty"`
	Dashboard    string          `gorm:"column:dashboard;type:json"                                  json:"dashboard,omitempty"`     // DecisionDashboard as JSON
	RawPrompt    string          `gorm:"column:raw_prompt;type:mediumtext"                           json:"raw_prompt,omitempty"`
	RawResponse  string          `gorm:"column:raw_response;type:mediumtext"                         json:"raw_response,omitempty"`
	PromptTokens int             `gorm:"column:prompt_tokens;default:0"                              json:"prompt_tokens"`
	OutputTokens int             `gorm:"column:output_tokens;default:0"                              json:"output_tokens"`
	LatencyMs    int             `gorm:"column:latency_ms;default:0"                                 json:"latency_ms"`
	ErrMessage   string          `gorm:"column:err_message;size:512"                                 json:"err_message,omitempty"`
	CreatedAt    time.Time       `gorm:"column:created_at;autoCreateTime"                            json:"created_at"`
	UpdatedAt    time.Time       `gorm:"column:updated_at;autoUpdateTime"                            json:"updated_at"`
}

func (AnalysisReport) TableName() string { return "analysis_reports" }

// AgentConversation is one persistent chat thread (Phase G10.9).
//
// Messages is a JSON-encoded []llm.ChatMessage — keeping history as a
// single TEXT/JSON column simplifies writes (one Save per turn) and
// reads (one SELECT + Unmarshal). For long threads we may want to
// move to a child table; defer until we have signal.
//
// Index on (ts_code, id desc) for the "recent conversations for this
// stock" list query.
type AgentConversation struct {
	ID        uint64    `gorm:"column:id;primaryKey;autoIncrement" json:"id"`
	TSCode    string    `gorm:"column:ts_code;size:16;not null;index:idx_ac_code_id,priority:1" json:"ts_code"`
	Strategy  string    `gorm:"column:strategy;size:32;not null" json:"strategy"`
	Messages  string    `gorm:"column:messages;type:json"        json:"messages"`
	CreatedAt time.Time `gorm:"column:created_at;autoCreateTime" json:"created_at"`
	UpdatedAt time.Time `gorm:"column:updated_at;autoUpdateTime;index:idx_ac_code_id,priority:2" json:"updated_at"`
}

func (AgentConversation) TableName() string { return "agent_conversations" }

// AnalysisReport status values (kept as constants so jobs/handlers
// don't typo them).
const (
	AnalysisStatusPending = "pending"
	AnalysisStatusRunning = "running"
	AnalysisStatusSuccess = "success"
	AnalysisStatusFailed  = "failed"
)

// Action / Trend vocabulary mirrored on DecisionDashboard so handlers
// can normalize free-form LLM output to a known enum.
const (
	ActionBuy    = "buy"
	ActionHold   = "hold"
	ActionSell   = "sell"
	ActionWatch  = "watch" // "I don't have a call yet, keep an eye"
	ActionSkip   = "skip"  // explicit "don't trade this"

	TrendBull     = "bull"
	TrendBear     = "bear"
	TrendSideways = "sideways"
)

// ValidAction reports whether s is a known Action value (defensive
// check on parsed LLM output — models sometimes emit "Buy" / "买入"
// / "bullish" instead of the canonical enum).
func ValidAction(s string) bool {
	switch s {
	case ActionBuy, ActionHold, ActionSell, ActionWatch, ActionSkip, "":
		return true
	}
	return false
}

// ValidTrend reports whether s is a known Trend value.
func ValidTrend(s string) bool {
	switch s {
	case TrendBull, TrendBear, TrendSideways, "":
		return true
	}
	return false
}