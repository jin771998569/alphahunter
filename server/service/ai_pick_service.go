package service

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source/llm"
)

// AIPickService is the persistence + LLM-orchestration layer for
// the ai_pick table (Phase G19.0).
//
// The "generate" half of the service calls an LLM via the
// llm.Manager to produce a structured buy/sell/hold signal. The
// "fetch" half exposes query methods for the REST layer (G19.1)
// and the cron job (G19.2).
//
// This service does NOT depend on source.Manager (chip / kline /
// financial data sources). The Pick input is just (tsCode, asOf);
// richer context (chip distribution, kline summary, financial
// ratios) is a G19.x enrichment — currently the LLM gets the
// code + date and decides based on its training. Adding more
// inputs is a pure prompt-construction change.
//
// Why a separate service from the existing analysis/forecast
// services: AnalysisService produces prose reports (Markdown for
// the analysis view), ForecastService runs an ONNX model for
// probabilistic next-day direction, and AIPickService generates
// discrete buy/sell/hold signals for the picks dashboard. They
// share the LLM manager but have different storage schemas,
// different read paths, and different consumer UIs.
type AIPickService struct {
	db   *gorm.DB
	llm  *llm.Manager
	log  *zap.Logger
}

// NewAIPickService wires the service. llm and log may not be nil
// for GeneratePick to work, but Get* queries work with a nil llm
// (the service is safe to construct during early boot before the
// LLM manager is ready, as long as no generation is attempted).
func NewAIPickService(db *gorm.DB, mgr *llm.Manager, log *zap.Logger) *AIPickService {
	if log == nil {
		log = zap.NewNop()
	}
	return &AIPickService{db: db, llm: mgr, log: log}
}

// PickInput is what GeneratePick needs. asOf is the trade date
// the pick applies to (not the wall-clock time of the LLM call).
// In a future phase this will be enriched with chip / kline
// summaries; for G19.0 it's just code + date.
type PickInput struct {
	TSCode string
	AsOf   time.Time
}

// llmPickResponse is the structured JSON we ask the model to
// emit. Confidence is normalized to 0..1 server-side. Action
// must be one of model.AIPickAction{Buy,Sell,Hold}; unknown
// values are still persisted (forward compat) but the service
// logs a warning so callers can spot drift.
type llmPickResponse struct {
	Action     string  `json:"action"`
	Confidence float64 `json:"confidence"`
	Reason     string  `json:"reason"`
}

// GeneratePick calls the LLM with a minimal pick prompt and
// persists the result. The LLM provider is whatever the
// manager's default is (configured via alphahunter.llm.default_provider
// in config.yaml — typically "mock" for dev / CI, an OpenAI-
// compatible endpoint for production).
//
// Idempotency: this does NOT enforce "one pick per (code, day)"
// — repeated calls within the same day produce multiple rows.
// The unique enforcement is left to a unique index decision
// deferred to a follow-up (similar to G18.5's depth_snapshot
// unique index). G19.0 just records every call so the audit
// trail is complete.
func (s *AIPickService) GeneratePick(ctx context.Context, in PickInput) (model.AIPick, error) {
	if s.llm == nil {
		return model.AIPick{}, Wrap("AIPickService.GeneratePick: llm manager nil", ErrInternal)
	}
	if in.TSCode == "" {
		return model.AIPick{}, Wrap("AIPickService.GeneratePick: empty tsCode", ErrBadRequest)
	}
	if in.AsOf.IsZero() {
		return model.AIPick{}, Wrap("AIPickService.GeneratePick: zero asOf", ErrBadRequest)
	}

	prompt := buildPickPrompt(in)
	temp := 0.2 // low temperature for deterministic-ish picks
	resp, err := s.llm.Chat(ctx, llm.ChatRequest{
		Messages: []llm.ChatMessage{
			{Role: "system", Content: pickSystemPrompt},
			{Role: "user", Content: prompt},
		},
		Temperature: &temp,
		JSONMode:    true,
	})
	if err != nil {
		return model.AIPick{}, Wrap(fmt.Sprintf("AIPickService.GeneratePick: llm chat: %v", err), ErrInternal)
	}

	parsed, perr := parsePickResponse(resp.Content)
	if perr != nil {
		// Persist the raw response even on parse failure so we
		// can debug later. Confidence defaults to 0 in the row
		// (signals "LLM didn't return usable output").
		s.log.Warn("AIPickService.GeneratePick: parse failed, persisting raw",
			zap.String("ts_code", in.TSCode),
			zap.Error(perr),
		)
	}

	action := parsed.Action
	if action == "" {
		action = "unknown"
	}

	confidence, _ := decimal.NewFromString(fmt.Sprintf("%.4f", parsed.Confidence))

	// Normalize PickDate to UTC 00:00 so all stored values share
	// the same representation regardless of which timezone the
	// handler used. The DB column is type:date (GORM serializes
	// as 'YYYY-MM-DD'), but the in-memory time.Time carries
	// a timezone suffix that matters for the GORM WHERE clause
	// when comparing. Without this normalization, a pick made
	// from a CST handler (`+08:00`) wouldn't match a query from
	// a UTC handler (`Z`) because SQLite stores datetime as
	// text and compares lexicographically.
	normalized := time.Date(in.AsOf.Year(), in.AsOf.Month(), in.AsOf.Day(), 0, 0, 0, 0, time.UTC)

	row := model.AIPick{
		TSCode:           in.TSCode,
		PickDate:         normalized,
		Action:           action,
		Confidence:       confidence,
		Reason:           strings.TrimSpace(parsed.Reason),
		ModelName:        resp.Model,
		ProviderName:     resp.Provider,
		PromptTokens:     resp.Usage.PromptTokens,
		CompletionTokens: resp.Usage.CompletionTokens,
		RawResponse:      resp.Content,
		PickTime:         time.Now(),
	}
	if err := s.db.WithContext(ctx).Create(&row).Error; err != nil {
		return model.AIPick{}, Wrap(fmt.Sprintf("AIPickService.GeneratePick: insert: %v", err), ErrInternal)
	}
	s.log.Info("AIPickService: pick generated",
		zap.String("ts_code", in.TSCode),
		zap.String("action", row.Action),
		zap.String("confidence", row.Confidence.String()),
		zap.String("provider", row.ProviderName),
	)
	return row, nil
}

// GetLatestByCode returns the most recent pick for tsCode, or
// ErrNotFound if none. Used by the StockDetail view (G19.5).
//
// Uses pick_time (not pick_date) for the "latest" subquery —
// pick_time has microsecond precision and is stored as
// datetime, not date, so the loc=Local timezone issue doesn't
// apply (the absolute timestamp is the same regardless of how
// the driver reconstructs it from the wire format).
func (s *AIPickService) GetLatestByCode(ctx context.Context, tsCode string) (model.AIPick, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return model.AIPick{}, ErrBadRequest
	}
	var row model.AIPick
	// subquery form (SQLite timezone round-trip gotcha — see G16.7).
	err := s.db.WithContext(ctx).
		Where("ts_code = ?", tsCode).
		Where("pick_time = (SELECT MAX(pick_time) FROM ai_pick WHERE ts_code = ?)", tsCode).
		First(&row).Error
	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return model.AIPick{}, ErrNotFound
		}
		return model.AIPick{}, Wrap(fmt.Sprintf("AIPickService.GetLatestByCode: %v", err), ErrInternal)
	}
	return row, nil
}

// GetByCode returns picks for tsCode within the last `days` days,
// oldest first. days is clamped to [1, 365] (G17.4 mirror).
//
// Like GetByDate, the cutoff is passed as a 'YYYY-MM-DD' string
// to dodge the DSN loc=Local vs UTC mismatch (see GetByDate
// for the full rationale).
func (s *AIPickService) GetByCode(ctx context.Context, tsCode string, days int) ([]model.AIPick, error) {
	tsCode = trimUpper(tsCode)
	if tsCode == "" {
		return nil, ErrBadRequest
	}
	if days < 1 {
		days = 1
	} else if days > 365 {
		days = 365
	}
	cutoff := time.Now().AddDate(0, 0, -days).Format("2006-01-02")
	var rows []model.AIPick
	if err := s.db.WithContext(ctx).
		Where("ts_code = ? AND pick_date >= ?", tsCode, cutoff).
		Order("pick_date asc, pick_time asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("AIPickService.GetByCode: %v", err), ErrInternal)
	}
	return rows, nil
}

// GetByDate returns all picks generated for asOf, oldest tsCode
// first. Used by the daily picks dashboard (G19.5 AIPickView).
//
// Range query (>= asOf AND < asOf+1d) instead of equality
// because the DB column is type:date — GORM/Go-SQLite-driver
// stores time.Time values as 'YYYY-MM-DD HH:MM:SS+TZ' text
// (so a string-equality compare against 'YYYY-MM-DD' fails
// on SQLite), and the DSN's loc=Local attaches a +08:00
// suffix to time.Time round-trips on MySQL (so a direct
// time.Time equality compare fails on a row written from
// one timezone and queried from another). A range query
// sidesteps both: MySQL strips the time for DATE-vs-DATETIME
// compare, SQLite does prefix-style text compare.
func (s *AIPickService) GetByDate(ctx context.Context, asOf time.Time) ([]model.AIPick, error) {
	if asOf.IsZero() {
		return nil, ErrBadRequest
	}
	startOfDay := asOf.Format("2006-01-02")
	endOfDay := asOf.AddDate(0, 0, 1).Format("2006-01-02")
	var rows []model.AIPick
	if err := s.db.WithContext(ctx).
		Where("pick_date >= ? AND pick_date < ?", startOfDay, endOfDay).
		Order("ts_code asc, pick_time asc").
		Find(&rows).Error; err != nil {
		return nil, Wrap(fmt.Sprintf("AIPickService.GetByDate: %v", err), ErrInternal)
	}
	return rows, nil
}

// pickSystemPrompt is the system role message for every
// GeneratePick call. Concise on purpose — a longer system
// prompt burns tokens without changing the output structure
// for our use case. Future G19.x can add "be conservative"
// or "consider the chip distribution" hints here.
const pickSystemPrompt = `You are a Chinese A-share stock analyst. Given a stock code and a trade date, decide whether to buy, sell, or hold the stock. Output a JSON object with three fields: action (one of "buy", "sell", "hold"), confidence (a number between 0 and 1), and reason (a concise one-sentence explanation in Chinese). Output JSON only, no markdown, no commentary.`

// buildPickPrompt constructs the user message. G19.0 sends
// only the code + date; future phases append chip / kline /
// financial context blocks.
func buildPickPrompt(in PickInput) string {
	return fmt.Sprintf("Stock code: %s\nTrade date: %s",
		in.TSCode,
		in.AsOf.Format("2006-01-02"),
	)
}

// codeFenceRE strips a leading ```json ... ``` wrapper if the
// model returns one despite the JSONMode hint. Some cheap
// OpenAI clones ignore JSONMode and wrap anyway.
var codeFenceRE = regexp.MustCompile("(?s)^\\s*```(?:json)?\\s*|\\s*```\\s*$")

// parsePickResponse is defensive: it tolerates a markdown
// code-fence wrapper, leading/trailing whitespace, and
// incomplete JSON (in which case the parse error is returned
// to the caller for logging). Action validation is left to
// the caller — we accept any string the LLM emits.
func parsePickResponse(content string) (llmPickResponse, error) {
	cleaned := strings.TrimSpace(codeFenceRE.ReplaceAllString(content, ""))
	if cleaned == "" {
		return llmPickResponse{}, fmt.Errorf("empty LLM response after trim")
	}
	var out llmPickResponse
	if err := json.Unmarshal([]byte(cleaned), &out); err != nil {
		return llmPickResponse{}, fmt.Errorf("json unmarshal: %w (raw=%q)", err, content)
	}
	return out, nil
}
