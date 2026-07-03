// Package prompt builds the (system, user) message pair fed to the LLM
// for one analysis call.
//
// The schema on the wire is JSON object matching model.DecisionDashboard.
// We embed the JSON schema into the system prompt so providers without
// native json_object mode can still produce parseable output (they'll
// sometimes wrap it in ```json fences — caller strips those before
// json.Unmarshal).
//
// Two public builders today:
//
//	Build()        — production prompt; pulls context from market.Service
//	BuildFromJSON()— test/eval entry point that takes pre-serialized context
//
// All template strings are kept as constants so future tweaks (e.g.
// a 港美股 variant, or a stricter R1-style "think first" preamble)
// can fork off without touching call sites.
package prompt

import (
	"encoding/json"
	"fmt"
	"strings"

	"alphahunter/model"
)

// SystemPrompt is the role + behavior contract. Kept in Chinese because
// the model produces best on Chinese A股 names / concepts in zh.
//
// We do NOT include today's date here — Build() injects it on every
// call so a stale cached prompt doesn't drift.
const SystemPrompt = `你是一名专业、克制的 A 股投研助手，遵守以下规则：

1. 只基于【资料区】中的事实回答；不要编造数字、日期或公告。
2. 输出必须是严格 JSON 对象，结构与下方 schema 完全一致；不允许 markdown 代码块包裹、不允许额外字段、不允许解释文字。
3. 评分 (score) 取值 0-100，反映"中期（5-20 个交易日）相对收益预期"：>75 偏多、45-75 中性、<45 偏空。
4. action 取值：buy / hold / sell / watch / skip。
5. trend 取值：bull / bear / sideways。
6. confidence 取值 0-1，表示你对本次判断的把握度，不要默认给 0.9。
7. risks / catalysts 必须给出具体内容（含数字 / 事件 / 时间窗口），不要写"宏观经济"这种空话。
8. reasoning 字段是给人类看的分析正文，使用 markdown；其它字段保持简洁。

JSON schema:
{
  "score": int,
  "action": "buy" | "hold" | "sell" | "watch" | "skip",
  "trend": "bull" | "bear" | "sideways",
  "confidence": number,
  "summary": string,
  "key_points": [string],
  "risks": [{"title": string, "detail": string, "severity": 1-5}],
  "catalysts": [{"title": string, "detail": string, "magnitude": 1-5}],
  "action_checklist": [{"kind": string, "detail": string, "priority": 1-5}],
  "reasoning": string
}`

// AnalysisContext is the structured payload passed to Build(). All
// fields are optional — the prompt still works with whatever subset
// is available, which matters when upstream data sources are flaky.
type AnalysisContext struct {
	TSCode      string             `json:"ts_code"`
	StockName   string             `json:"stock_name,omitempty"`
	AsOf        string             `json:"as_of"` // RFC3339; injected as "today"
	Quote       *QuoteSnapshot     `json:"quote,omitempty"`
	Klines      []KlineBar         `json:"klines,omitempty"`      // recent daily bars
	Indicators  map[string]float64 `json:"indicators,omitempty"`  // MA20 / RSI / etc.
	Fundamentals *Fundamentals     `json:"fundamentals,omitempty"`
	News        []NewsItem         `json:"news,omitempty"`
	// TechAnalysis (Phase G11.6) is the slim view of the G11
	// technical-analysis pipeline — composite score, recommendation,
	// recent indicator values, signals, and patterns. The LLM should
	// weight this heavily when present since it captures objective
	// market structure that prose prompts can't easily express.
	TechAnalysis *TechAnalysisPayload `json:"tech_analysis,omitempty"`
}

// TechAnalysisPayload is the prompt-side shape of the G11.4
// TechAnalysisResult. Deliberately slimmer than the API response —
// we ship only what helps the LLM reason (last-bar indicator
// values + the trailing-window signal/pattern list), not the full
// 60-bar indicator series that would blow the token budget.
type TechAnalysisPayload struct {
	CompositeScore float64            `json:"composite_score"`   // -100..+100
	Recommendation string             `json:"recommendation"`    // buy / hold / sell
	LastIndicators map[string]float64 `json:"last_indicators"`   // MA5/MA10/MA20/MACD DIF/DEA/HIST/KDJ K/D/J/RSI/BOLL mid/up/dn
	Signals        []TechSignalItem   `json:"signals,omitempty"` // trailing-window indicator signals
	Patterns       []TechSignalItem   `json:"patterns,omitempty"` // trailing-window chart patterns
}

// TechSignalItem is one signal or pattern entry passed to the LLM.
// Mirrors the SignalSummary struct on the API side minus the source
// tag (the field is denormalized into a separate slice on the LLM
// payload so the model doesn't have to filter).
type TechSignalItem struct {
	Type      string  `json:"type"`
	Direction string  `json:"direction"` // bullish / bearish / neutral
	Strength  float64 `json:"strength"`  // 0..1
	Note      string  `json:"note,omitempty"`
}

// QuoteSnapshot is a slim view used inside the prompt (we don't want
// to leak every internal decimal.NullDecimal into the LLM context).
type QuoteSnapshot struct {
	Price      float64 `json:"price"`
	ChangePct  float64 `json:"change_pct"`
	Open       float64 `json:"open,omitempty"`
	High       float64 `json:"high,omitempty"`
	Low        float64 `json:"low,omitempty"`
	Volume     float64 `json:"volume,omitempty"`
	Amount     float64 `json:"amount,omitempty"`
	Turnover   float64 `json:"turnover_rate,omitempty"`
	PreClose   float64 `json:"pre_close,omitempty"`
}

// KlineBar is one daily bar summarized for the prompt.
type KlineBar struct {
	Date      string  `json:"date"`       // YYYY-MM-DD
	Open      float64 `json:"open"`
	High      float64 `json:"high"`
	Low       float64 `json:"low"`
	Close     float64 `json:"close"`
	Volume    float64 `json:"volume"`
	Amount    float64 `json:"amount,omitempty"`
	ChangePct float64 `json:"change_pct"`
}

// Fundamentals is the slim view of the latest financial report.
type Fundamentals struct {
	ReportDate  string  `json:"report_date,omitempty"`
	Revenue     float64 `json:"revenue,omitempty"`
	NetProfit   float64 `json:"net_profit,omitempty"`
	ROE         float64 `json:"roe,omitempty"`
	PE          float64 `json:"pe,omitempty"`
	PB          float64 `json:"pb,omitempty"`
	PSR         float64 `json:"psr,omitempty"`
	GrossMargin float64 `json:"gross_margin,omitempty"`
}

// NewsItem is one headline + URL + ts. We don't pipe full body —
// token cost.
type NewsItem struct {
	Title    string `json:"title"`
	URL      string `json:"url,omitempty"`
	Source   string `json:"source,omitempty"`
	PubTime  string `json:"pub_time,omitempty"` // RFC3339
	Sentiment string `json:"sentiment,omitempty"` // positive/negative/neutral (G10.6)
}

// Build produces the (system, user) message pair for one analysis call.
//
// The user message embeds the AnalysisContext as JSON, so the LLM has
// both the schema definition (in system) and the data (in user) in
// one place. We DO NOT inject system-provided context (as_of) by hand —
// Build sets it from ctx.AsOf.
func Build(ctx AnalysisContext) (system, user string) {
	if strings.TrimSpace(ctx.AsOf) == "" {
		ctx.AsOf = "unknown-as_of"
	}
	system = SystemPrompt
	user = buildUser(ctx)
	return system, user
}

// BuildFromJSON is the test-friendly entry — accepts a pre-built JSON
// string for the context (so tests don't have to construct the whole
// struct tree just to exercise the template logic).
func BuildFromJSON(ctxJSON, asOf string) (system, user string) {
	if asOf == "" {
		asOf = "unknown-as_of"
	}
	wrapped := struct {
		AsOf    string          `json:"as_of"`
		Context json.RawMessage `json:"context"`
	}{
		AsOf:    asOf,
		Context: json.RawMessage(ctxJSON),
	}
	b, err := json.MarshalIndent(wrapped, "", "  ")
	if err != nil {
		// Should never happen with our types; fall back to raw.
		user = fmt.Sprintf("资料区:\n%s", ctxJSON)
		return system, user
	}
	return SystemPrompt, fmt.Sprintf("资料区（as_of=%s）：\n%s", asOf, string(b))
}

func buildUser(ctx AnalysisContext) string {
	b, err := json.MarshalIndent(ctx, "", "  ")
	if err != nil {
		// Shouldn't happen — our types are JSON-safe.
		return fmt.Sprintf("资料区（as_of=%s）：\n%+v", ctx.AsOf, ctx)
	}
	return fmt.Sprintf("资料区（as_of=%s）：\n%s", ctx.AsOf, string(b))
}

// ParseDashboard extracts a DecisionDashboard from raw LLM output.
//
// LLMs occasionally wrap JSON in ```json fences or add leading/
// trailing prose. This helper:
//   1. strips ``` fences,
//   2. tries to parse as-is,
//   3. on failure, attempts to find the first balanced {...} substring
//      and parse just that (handles "Here you go: {...} bye").
//
// On any failure, returns an error whose message includes a truncated
// preview of the raw text — invaluable for debugging model drift.
func ParseDashboard(raw string) (model.DecisionDashboard, error) {
	cleaned := stripCodeFence(raw)
	cleaned = strings.TrimSpace(cleaned)
	var out model.DecisionDashboard
	if err := json.Unmarshal([]byte(cleaned), &out); err == nil {
		return out, nil
	} else if extracted, ok := extractJSONObject(cleaned); ok {
		if err2 := json.Unmarshal([]byte(extracted), &out); err2 == nil {
			return out, nil
		}
	}
	return model.DecisionDashboard{}, fmt.Errorf("prompt: parse dashboard: not a valid JSON object (raw=%q)", truncate(raw, 200))
}

// extractJSONObject returns the first balanced {...} substring of s.
// Returns ok=false if no balanced object exists. Doesn't validate
// that what's inside is JSON — caller tries Unmarshal and decides.
func extractJSONObject(s string) (string, bool) {
	start := strings.Index(s, "{")
	if start < 0 {
		return "", false
	}
	depth := 0
	inStr := false
	escape := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if escape {
			escape = false
			continue
		}
		if c == '\\' && inStr {
			escape = true
			continue
		}
		if c == '"' {
			inStr = !inStr
			continue
		}
		if inStr {
			continue
		}
		switch c {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return s[start : i+1], true
			}
		}
	}
	return "", false
}

// stripCodeFence removes ```...``` fences (with or without language tag)
// that some LLMs add around JSON despite system-prompt instructions not to.
func stripCodeFence(s string) string {
	s = strings.TrimSpace(s)
	if !strings.HasPrefix(s, "```") {
		return s
	}
	// Drop opening fence line (``` or ```json)
	if i := strings.Index(s, "\n"); i > 0 {
		s = s[i+1:]
	}
	// Drop closing fence
	if i := strings.LastIndex(s, "```"); i > 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "...(truncated)"
}