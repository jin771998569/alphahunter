package model

import (
	"time"

	"github.com/shopspring/decimal"
)

// AIPick is one LLM-generated stock pick (Phase G19).
//
// One row per LLM call: a single pick for one ts_code on one trade
// date, with the model's action (buy / sell / hold), self-reported
// confidence, and a human-readable reason. The raw LLM response is
// persisted for debugging / audit / model-comparison purposes — even
// after a model upgrade, old rows stay readable.
//
// Schema design notes:
//
//   - (ts_code, pick_date) composite index is the hot path: "give me
//     today's picks" + "give me history for this code" both scan
//     this index. (ts_code, pick_time) is also useful for "latest
//     pick for this code" — but that's the same row as
//     MAX(pick_time) WHERE ts_code = ? which the existing index
//     covers. Don't add a separate (ts_code, pick_time) index
//     unless profiling shows the (ts_code, pick_date) path is
//     too slow on large recent-pick queries (unlikely).
//
//   - Action is a string (not enum) to leave room for LLM
//     responses that don't fit a fixed taxonomy (e.g. "trim",
//     "hold_tight", "wait_pullback"). Service layer validates
//     the well-known values; DB stores whatever comes back.
//
//   - Confidence is decimal(5,4) so 0.0000-1.0000 maps cleanly.
//     LLMs that emit probabilities in different ranges need
//     normalization in the service layer.
//
//   - ModelName + ProviderName are written at insert time so a
//     model swap doesn't lose attribution for old picks. The
//     pair (ModelName, ProviderName) is the canonical "which
//     model produced this" key.
//
//   - RawResponse is the verbatim LLM output. Capped at TEXT
//     (max 65535 bytes) — should be plenty for the JSON
//     response we ask for. If a future model returns longer
//     prose, switch to MEDIUMTEXT.
//
//   - PromptTokens / CompletionTokens are filled in from
//     ChatResponse.Usage for cost tracking. Zero is a valid
//     value (mock provider, free clones).
type AIPick struct {
	ID               uint64          `gorm:"column:id;primaryKey;autoIncrement"                                                   json:"id"`
	TSCode           string          `gorm:"column:ts_code;size:16;not null;index:idx_ap_code_date,priority:1"                    json:"ts_code"`
	PickDate         time.Time       `gorm:"column:pick_date;type:date;not null;index:idx_ap_code_date,priority:2"                 json:"pick_date"`
	Action           string          `gorm:"column:action;size:16;not null"                                                       json:"action"`
	Confidence       decimal.Decimal `gorm:"column:confidence;type:decimal(5,4);not null;default:0"                                json:"confidence"`
	Reason           string          `gorm:"column:reason;type:text"                                                               json:"reason"`
	ModelName        string          `gorm:"column:model_name;size:64;not null;default:''"                                          json:"model_name"`
	ProviderName     string          `gorm:"column:provider_name;size:32;not null;default:''"                                      json:"provider_name"`
	PromptTokens     int             `gorm:"column:prompt_tokens;not null;default:0"                                               json:"prompt_tokens"`
	CompletionTokens int             `gorm:"column:completion_tokens;not null;default:0"                                           json:"completion_tokens"`
	RawResponse      string          `gorm:"column:raw_response;type:text"                                                         json:"raw_response,omitempty"`
	PickTime         time.Time       `gorm:"column:pick_time;not null"                                                            json:"pick_time"`
	CreatedAt        time.Time       `gorm:"column:created_at;autoCreateTime"                                                      json:"created_at"`
	UpdatedAt        time.Time       `gorm:"column:updated_at;autoUpdateTime"                                                      json:"updated_at"`
}

func (AIPick) TableName() string { return "ai_pick" }

// Well-known action values. The service layer validates picks
// against this set; unknown values are still stored (forward
// compat) but flagged in logs.
const (
	AIPickActionBuy  = "buy"
	AIPickActionSell = "sell"
	AIPickActionHold = "hold"
)
