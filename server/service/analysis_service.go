// AnalysisService orchestrates one AI decision-dashboard run.
//
// Flow:
//
//	1. Build the AnalysisContext (quote / kline / indicators / news)
//	2. Run the prompt template against the LLM Manager
//	3. Parse the LLM JSON output into DecisionDashboard
//	4. Persist AnalysisReport (status pending → running → success/failed)
//
// Persistence is the source of truth: even on parse failure we save
// the raw response + err_message so an operator can re-parse later
// (LLM drift, schema change, etc.).
//
// Failures are recoverable: callers can GET /api/v1/analyses/:id and
// see status=failed with a reason; the row is never deleted.
package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source/llm"
	"alphahunter/service/prompt"
)

// AnalysisService is the entry point used by api/v1/analysis.go and
// (later) the daily_analysis cron job.
type AnalysisService struct {
	db   *gorm.DB
	llm  *llm.Manager
	mkt  *MarketService          // for context (quote / kline / etc.) — nullable
	news NewsProvider            // injected; stubbed in tests
	tech *TechAnalysisService    // for the G11.6 prompt injection — nullable
	log  *zap.Logger
}

// NewsProvider is the narrow surface AnalysisService needs from G10.6.
// Defined here as an interface so tests can inject a fake without
// depending on the news package.
type NewsProvider interface {
	RecentNews(ctx context.Context, tsCode string, since time.Time, limit int) ([]prompt.NewsItem, error)
}

// NewAnalysisService wires the service. db / llm are required; mkt,
// news, and tech may be nil (calls degrade gracefully — empty
// context). The tech dependency is the G11.6 add: when present, the
// LLM prompt includes structured indicator signals + patterns.
func NewAnalysisService(
	db *gorm.DB,
	llmMgr *llm.Manager,
	mkt *MarketService,
	news NewsProvider,
	tech *TechAnalysisService,
	log *zap.Logger,
) *AnalysisService {
	if db == nil {
		panic("service.AnalysisService: db is required")
	}
	if llmMgr == nil {
		panic("service.AnalysisService: llm manager is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &AnalysisService{db: db, llm: llmMgr, mkt: mkt, news: news, tech: tech, log: log}
}

// AnalyzeRequest is the input to Analyze.
type AnalyzeRequest struct {
	TSCode     string    // required, "600519.SH" format
	AsOf       time.Time // defaults to time.Now()
	Provider   string    // optional LLM provider name; "" → default
	LookbackDays int     // for kline fetch; default 60
	NewsLimit  int       // default 10
}

// Analyze runs the full pipeline. Always returns an AnalysisReport —
// even on failure, the row exists with status=failed and err_message
// populated. So callers can just store the returned id and poll.
//
// The returned report has the parsed Dashboard populated on success;
// on failure Dashboard is nil and ErrMessage has the reason.
func (s *AnalysisService) Analyze(ctx context.Context, req AnalyzeRequest) (*model.AnalysisReport, error) {
	if req.TSCode == "" {
		return nil, Wrap("Analyze:empty-tscode", ErrBadRequest)
	}
	if req.AsOf.IsZero() {
		req.AsOf = time.Now()
	}
	if req.LookbackDays <= 0 {
		req.LookbackDays = 60
	}
	if req.NewsLimit <= 0 {
		req.NewsLimit = 10
	}

	// 1) Persist pending row first so an audit trail exists even if
	// the LLM call hangs / process crashes mid-flight.
	//
	// Dashboard is initialized to "{}" because the column is
	// type:json; MySQL 8 strict mode rejects empty string "" on
	// insert. Same applies to RawPrompt / RawResponse columns
	// (mediumtext) which accept "" but we initialize anyway for
	// symmetry / cleaner row inspection.
	report := &model.AnalysisReport{
		TSCode:    req.TSCode,
		AsOf:      req.AsOf,
		Status:    model.AnalysisStatusPending,
		Dashboard: "{}",
	}
	if err := s.db.WithContext(ctx).Create(report).Error; err != nil {
		return nil, Wrap("Analyze:create-pending", err)
	}

	// 2) Build context (quote / kline / news). Best-effort: any
	// sub-source failure just leaves the corresponding field empty.
	pctx := s.buildContext(ctx, req)
	system, user := prompt.Build(pctx)

	report.Status = model.AnalysisStatusRunning
	if err := s.db.WithContext(ctx).Model(report).Updates(map[string]any{
		"status":     model.AnalysisStatusRunning,
		"raw_prompt": truncateForDB(user, 60_000),
	}).Error; err != nil {
		s.log.Warn("analysis: failed to flip pending → running", zap.Error(err))
	}

	// 3) Call LLM.
	chatReq := llm.ChatRequest{
		Messages: []llm.ChatMessage{
			{Role: llm.RoleSystem, Content: system},
			{Role: llm.RoleUser, Content: user},
		},
		JSONMode: true,
	}
	chatResp, err := func() (*llm.ChatResponse, error) {
		if req.Provider == "" {
			return s.llm.Chat(ctx, chatReq)
		}
		return s.llm.ChatWith(ctx, req.Provider, chatReq)
	}()
	if err != nil {
		s.markFailed(report, err)
		return report, nil // report itself is non-nil; ErrMessage populated
	}

	// 4) Parse + persist.
	report.RawResponse = truncateForDB(chatResp.Content, 200_000)
	report.Provider = chatResp.Provider
	report.Model = chatResp.Model
	report.PromptTokens = chatResp.Usage.PromptTokens
	report.OutputTokens = chatResp.Usage.CompletionTokens
	report.LatencyMs = int(chatResp.Latency / time.Millisecond)

	dash, parseErr := prompt.ParseDashboard(chatResp.Content)
	if parseErr != nil {
		s.markFailed(report, parseErr)
		return report, nil
	}

	dbJSON, _ := json.Marshal(dash)
	report.Dashboard = string(dbJSON)
	report.Score = dash.Score
	report.Action = dash.Action
	report.Trend = dash.Trend
	if dash.Confidence > 0 {
		report.Confidence = decimal.NullDecimal{Decimal: decimal.NewFromFloat(dash.Confidence), Valid: true}
	}
	report.Status = model.AnalysisStatusSuccess

	if err := s.db.WithContext(ctx).Save(report).Error; err != nil {
		return report, Wrap("Analyze:save-success", err)
	}
	return report, nil
}

// GetByID returns one report. Returns ErrNotFound if missing.
func (s *AnalysisService) GetByID(ctx context.Context, id uint64) (*model.AnalysisReport, error) {
	var r model.AnalysisReport
	if err := s.db.WithContext(ctx).First(&r, id).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, Wrap(fmt.Sprintf("GetByID:%d", id), ErrNotFound)
		}
		return nil, Wrap(fmt.Sprintf("GetByID:%d", id), err)
	}
	return &r, nil
}

// ListFilter narrows List.
type ListFilter struct {
	TSCode string // exact match; "" = no filter
	Status string // exact match; "" = no filter
	Limit  int    // 1..100, default 20
	Offset int    // >= 0
}

// List returns reports ordered newest-first by id desc.
func (s *AnalysisService) List(ctx context.Context, f ListFilter) ([]model.AnalysisReport, int, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	q := s.db.WithContext(ctx).Model(&model.AnalysisReport{})
	if f.TSCode != "" {
		q = q.Where("ts_code = ?", f.TSCode)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, Wrap("List:count", err)
	}
	var rows []model.AnalysisReport
	if err := q.Order("id desc").Limit(f.Limit).Offset(f.Offset).Find(&rows).Error; err != nil {
		return nil, 0, Wrap("List:find", err)
	}
	return rows, int(total), nil
}

// ---- internals ----

func (s *AnalysisService) buildContext(ctx context.Context, req AnalyzeRequest) prompt.AnalysisContext {
	out := prompt.AnalysisContext{
		TSCode: req.TSCode,
		AsOf:   req.AsOf.Format(time.RFC3339),
	}

	// stock name lookup (DB)
	var st model.Stock
	if err := s.db.WithContext(ctx).Where("ts_code = ?", req.TSCode).First(&st).Error; err == nil {
		out.StockName = st.Name
	}

	// quote
	if s.mkt != nil {
		if q, err := s.mkt.GetQuote(ctx, req.TSCode); err == nil {
			out.Quote = &prompt.QuoteSnapshot{
				Price:     nullDecimalToFloat(q.Price),
				PreClose:  nullDecimalToFloat(q.PreClose),
				Open:      nullDecimalToFloat(q.Open),
				High:      nullDecimalToFloat(q.High),
				Low:       nullDecimalToFloat(q.Low),
				Volume:    nullDecimalToFloat(q.Vol),
				Amount:    nullDecimalToFloat(q.Amount),
			}
			if out.Quote.PreClose > 0 {
				out.Quote.ChangePct = (out.Quote.Price - out.Quote.PreClose) / out.Quote.PreClose * 100
			}
		}

		// klines (recent daily)
		end := req.AsOf
		start := end.AddDate(0, 0, -req.LookbackDays)
		if bars, err := s.mkt.GetKline(ctx, req.TSCode, "daily", start, end); err == nil {
			out.Klines = make([]prompt.KlineBar, 0, len(bars))
			for _, b := range bars {
				kb := prompt.KlineBar{
					Date:      b.TradeTime.Format("2006-01-02"),
					Open:      nullDecimalToFloat(b.Open),
					High:      nullDecimalToFloat(b.High),
					Low:       nullDecimalToFloat(b.Low),
					Close:     nullDecimalToFloat(b.Close),
					Volume:    nullDecimalToFloat(b.Vol),
					Amount:    nullDecimalToFloat(b.Amount),
					ChangePct: nullDecimalToFloat(b.ChangePct),
				}
				out.Klines = append(out.Klines, kb)
			}
		}
	}

	// news (G10.6)
	if s.news != nil {
		if items, err := s.news.RecentNews(ctx, req.TSCode, req.AsOf.AddDate(0, 0, -3), req.NewsLimit); err == nil {
			out.News = items
		} else {
			s.log.Warn("news fetch failed; continuing without", zap.Error(err))
		}
	}

	// tech analysis (G11.6). Runs the G11 indicator pipeline and
	// injects a slim payload (last-bar indicators + signals +
	// patterns) into the prompt. Optional — when s.tech is nil we
	// skip this section entirely and the LLM only sees the raw kline.
	if s.tech != nil {
		techResult, terr := s.tech.Analyze(ctx, TechAnalyzeRequest{
			TSCode: req.TSCode,
			Days:   req.LookbackDays,
		})
		if terr != nil {
			s.log.Warn("tech analysis fetch failed; continuing without",
				zap.String("ts_code", req.TSCode),
				zap.Error(terr))
		} else {
			out.TechAnalysis = ToTechAnalysisPayload(techResult)
		}
	}

	return out
}

func (s *AnalysisService) markFailed(report *model.AnalysisReport, err error) {
	report.Status = model.AnalysisStatusFailed
	report.ErrMessage = truncateForDB(err.Error(), 510)
	if saveErr := s.db.Save(report).Error; saveErr != nil {
		s.log.Error("analysis: failed to persist failure state",
			zap.Uint64("id", report.ID),
			zap.Error(saveErr),
		)
	}
}

func truncateForDB(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "...(truncated)"
}

// nullDecimalToFloat returns the float64 value of a NullDecimal, or 0
// when invalid. shopspring/decimal's NullDecimal intentionally has no
// Float64 method (you'd want to be explicit about precision loss), so
// we wrap the call site that doesn't care (LLM context assembly).
func nullDecimalToFloat(d decimal.NullDecimal) float64 {
	if !d.Valid {
		return 0
	}
	return d.Decimal.InexactFloat64()
}