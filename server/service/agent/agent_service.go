// Package agent provides the Agent 策略问股 chat API (Phase G10.9).
//
// The agent is a multi-turn chat with one of several pre-defined
// strategy templates. Each strategy is a distinct system prompt
// (均线交叉 / 缠论 / 波浪 / 趋势跟随 / 事件驱动 / 成长质量) that biases
// the LLM toward a specific analytical lens. Conversations persist
// across requests so users can iterate ("再深挖一下", "对比上周").
//
// Endpoints (api/v1/agent.go):
//
//	POST /api/v1/agent/chat   — send a message, get reply + history
//	GET  /api/v1/agent/:id    — read past conversation
//
// Coverage in G10.9: 6 strategy templates, mock-friendly service,
// SQLite-compatible GORM model. Streaming and tool-calling are out
// of scope (the reference project's Agent chat doesn't stream either).
package agent

import (
	"context"
	"fmt"
	"strings"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/service/prompt"
	"alphahunter/source/llm"
)

// Service is the entry point used by api/v1/agent.go.
type Service struct {
	db  *gorm.DB
	llm *llm.Manager
	mkt *service.MarketService
	log *zap.Logger
}

// NewService wires the agent. db / llm are required; mkt may be nil
// (chat works without market context, just no quote/kline in prompt).
func NewService(db *gorm.DB, llmMgr *llm.Manager, mkt *service.MarketService, log *zap.Logger) *Service {
	if db == nil {
		panic("agent.Service: db is required")
	}
	if llmMgr == nil {
		panic("agent.Service: llm manager is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &Service{db: db, llm: llmMgr, mkt: mkt, log: log}
}

// ---- Strategies ----

// Strategy is a named analytical lens. Name is the public id used in
// API requests; SystemPrompt is prepended to every chat message.
type Strategy struct {
	Name         string
	Description  string
	SystemPrompt string
}

// Strategies is the registry of available strategies. 6 today,
// matching the reference project's main categories (cut down from 15
// to keep prompts concise and testable).
var Strategies = []Strategy{
	{
		Name:        "ma_cross",
		Description: "均线交叉：5/10/20/60 日均线金叉死叉、多空排列",
		SystemPrompt: `你是「均线交叉」分析师。基于【资料区】中的 K 线数据：
- 计算 MA5 / MA10 / MA20 / MA60；
- 判断当前是金叉还是死叉、多头排列还是空头排列；
- 给出短期/中期趋势判断；
回答简洁（200 字内），使用 markdown，可列要点。`,
	},
	{
		Name:        "chan",
		Description: "缠论：笔、线段、中枢、买卖点",
		SystemPrompt: `你是「缠论」分析师。基于【资料区】中的 K 线数据：
- 识别最近的笔和线段；
- 标注中枢区间；
- 给出第一/二/三类买卖点判断；
回答简洁（200 字内），使用 markdown 标注价格位。`,
	},
	{
		Name:        "elliott_wave",
		Description: "波浪理论：驱动浪 + 调整浪，当前所处浪级",
		SystemPrompt: `你是「波浪理论」分析师。基于【资料区】中的 K 线数据：
- 标注当前可能所处的浪级（1-5 浪驱动 / A-B-C 调整）；
- 给出关键支撑阻力位；
- 判断是否启动新一轮行情；
回答简洁（200 字内）。`,
	},
	{
		Name:        "trend_following",
		Description: "趋势跟随：多头排列 + 上升通道 + 突破",
		SystemPrompt: `你是「趋势跟随」分析师。基于【资料区】中的 K 线数据：
- 判断是否处于上升/下降趋势；
- 识别通道、支撑阻力；
- 给出顺势入场点位与止损建议；
回答简洁（200 字内），使用 markdown。`,
	},
	{
		Name:        "event_driven",
		Description: "事件驱动：公告 / 重组 / 业绩超预期",
		SystemPrompt: `你是「事件驱动」分析师。基于【资料区】中的新闻 / 公告：
- 找出影响最大的 1-2 个事件；
- 评估事件对未来 1-4 周的潜在影响；
- 提示风险（减持、解禁、诉讼）；
回答简洁（200 字内）。`,
	},
	{
		Name:        "growth_quality",
		Description: "成长质量：ROE / 营收增长 / 毛利率",
		SystemPrompt: `你是「成长质量」分析师。基于【资料区】中的财务数据：
- 评估营收/利润增速趋势（YoY / QoQ）；
- 看 ROE / 毛利率是否稳定或改善；
- 给出质量评级（A/B/C/D）和简要逻辑；
回答简洁（200 字内），使用 markdown。`,
	},
}

// StrategyByName looks up a strategy by name. Returns ok=false if
// not registered.
func StrategyByName(name string) (Strategy, bool) {
	for _, s := range Strategies {
		if s.Name == name {
			return s, true
		}
	}
	return Strategy{}, false
}

// Names returns the list of strategy names (for /agent/strategies).
func Names() []string {
	out := make([]string, 0, len(Strategies))
	for _, s := range Strategies {
		out = append(out, s.Name)
	}
	return out
}

// ---- Chat request / response ----

// ChatRequest is the input to Chat.
type ChatRequest struct {
	// Strategy is one of Strategies[i].Name; required.
	Strategy string
	// TSCode is the stock this conversation is about; required.
	TSCode string
	// Message is the new user message; required.
	Message string
	// ConversationID is the existing conversation to continue (0 = new).
	ConversationID uint64
	// Provider overrides the default LLM provider ("" = default).
	Provider string
}

// ChatResponse is the output of Chat.
type ChatResponse struct {
	ConversationID uint64           `json:"conversation_id"`
	Reply          string           `json:"reply"`
	Messages       []llm.ChatMessage `json:"messages"` // full history including the new turn
}

// Chat runs one turn of conversation.
//
// Flow:
//  1. Load strategy + verify it's registered
//  2. Load existing conversation (if ConversationID > 0) and rebuild messages
//  3. Build context (quote + recent kline) — best effort
//  4. Compose final message list: [system, context_user_msg, ...history, new_user_msg]
//  5. Call LLM
//  6. Append assistant reply to history, save, return
//
// The context_user_msg is the FIRST user turn and embeds quote/kline
// data; subsequent turns use plain history. This keeps each turn
// focused on the user's actual question rather than re-pasted market
// data.
func (s *Service) Chat(ctx context.Context, req ChatRequest) (*ChatResponse, error) {
	if req.Strategy == "" {
		return nil, service.Wrap("agent.Chat:empty-strategy", service.ErrBadRequest)
	}
	if req.TSCode == "" {
		return nil, service.Wrap("agent.Chat:empty-tscode", service.ErrBadRequest)
	}
	if strings.TrimSpace(req.Message) == "" {
		return nil, service.Wrap("agent.Chat:empty-message", service.ErrBadRequest)
	}

	strat, ok := StrategyByName(req.Strategy)
	if !ok {
		return nil, service.Wrap("agent.Chat:unknown-strategy:"+req.Strategy, service.ErrBadRequest)
	}

	// Load or create conversation.
	conv := &model.AgentConversation{
		TSCode:   req.TSCode,
		Strategy: req.Strategy,
		Messages: "[]",
	}
	if req.ConversationID > 0 {
		var existing model.AgentConversation
		if err := s.db.WithContext(ctx).First(&existing, req.ConversationID).Error; err != nil {
			if err == gorm.ErrRecordNotFound {
				return nil, service.Wrap(fmt.Sprintf("agent.Chat:conv-not-found:%d", req.ConversationID), service.ErrNotFound)
			}
			return nil, service.Wrap("agent.Chat:load-conv", err)
		}
		conv = &existing
	}

	// Parse history.
	var history []llm.ChatMessage
	if conv.Messages != "" {
		_ = jsonUnmarshal([]byte(conv.Messages), &history)
	}

	// Build context message (only on the FIRST turn of a conversation;
	// afterwards, history carries the context implicitly).
	var messages []llm.ChatMessage
	messages = append(messages, llm.ChatMessage{
		Role:    llm.RoleSystem,
		Content: strat.SystemPrompt,
	})
	if len(history) == 0 && s.mkt != nil {
		ctxMsg := s.buildContextMessage(ctx, req.TSCode)
		if ctxMsg != "" {
			messages = append(messages, llm.ChatMessage{
				Role:    llm.RoleUser,
				Content: ctxMsg,
			})
			messages = append(messages, llm.ChatMessage{
				Role:    llm.RoleAssistant,
				Content: "(收到行情数据，请基于此回答后续问题)",
			})
		}
	}
	messages = append(messages, history...)
	messages = append(messages, llm.ChatMessage{
		Role:    llm.RoleUser,
		Content: req.Message,
	})

	// Call LLM.
	chatReq := llm.ChatRequest{Messages: messages}
	chatResp, err := func() (*llm.ChatResponse, error) {
		if req.Provider == "" {
			return s.llm.Chat(ctx, chatReq)
		}
		return s.llm.ChatWith(ctx, req.Provider, chatReq)
	}()
	if err != nil {
		return nil, service.Wrap("agent.Chat:llm", err)
	}

	// Append assistant reply to history.
	history = append(history,
		llm.ChatMessage{Role: llm.RoleUser, Content: req.Message},
		llm.ChatMessage{Role: llm.RoleAssistant, Content: chatResp.Content},
	)
	newHistoryJSON, _ := jsonMarshal(history)
	conv.Messages = string(newHistoryJSON)

	if conv.ID == 0 {
		if err := s.db.WithContext(ctx).Create(conv).Error; err != nil {
			return nil, service.Wrap("agent.Chat:create-conv", err)
		}
	} else {
		if err := s.db.WithContext(ctx).Save(conv).Error; err != nil {
			return nil, service.Wrap("agent.Chat:update-conv", err)
		}
	}

	return &ChatResponse{
		ConversationID: conv.ID,
		Reply:          chatResp.Content,
		Messages:       messages,
	}, nil
}

// GetByID returns one conversation with its full history.
func (s *Service) GetByID(ctx context.Context, id uint64) (*model.AgentConversation, error) {
	var c model.AgentConversation
	if err := s.db.WithContext(ctx).First(&c, id).Error; err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, service.Wrap(fmt.Sprintf("agent.GetByID:%d", id), service.ErrNotFound)
		}
		return nil, service.Wrap(fmt.Sprintf("agent.GetByID:%d", id), err)
	}
	return &c, nil
}

// ListConversations returns the most recent conversations for a stock
// (or all if tsCode == ""), newest first.
func (s *Service) ListConversations(ctx context.Context, tsCode string, limit int) ([]model.AgentConversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	q := s.db.WithContext(ctx).Model(&model.AgentConversation{})
	if tsCode != "" {
		q = q.Where("ts_code = ?", tsCode)
	}
	var rows []model.AgentConversation
	if err := q.Order("id desc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, service.Wrap("agent.List", err)
	}
	return rows, nil
}

// ---- internals ----

func (s *Service) buildContextMessage(ctx context.Context, tsCode string) string {
	if s.mkt == nil {
		return ""
	}
	pctx := prompt.AnalysisContext{
		TSCode: tsCode,
		AsOf:   "now",
	}
	var st model.Stock
	if err := s.db.WithContext(ctx).Where("ts_code = ?", tsCode).First(&st).Error; err == nil {
		pctx.StockName = st.Name
	}
	if q, err := s.mkt.GetQuote(ctx, tsCode); err == nil {
		pctx.Quote = &prompt.QuoteSnapshot{
			Price:    nullDecimalToFloatShim(q.Price),
			PreClose: nullDecimalToFloatShim(q.PreClose),
		}
		if pctx.Quote.PreClose > 0 {
			pctx.Quote.ChangePct = (pctx.Quote.Price - pctx.Quote.PreClose) / pctx.Quote.PreClose * 100
		}
	}
	bars, _ := s.mkt.GetKline(ctx, tsCode, "daily", timeAddDays(-60), timeNow())
	for _, b := range bars {
		pctx.Klines = append(pctx.Klines, prompt.KlineBar{
			Date:      b.TradeTime.Format("2006-01-02"),
			Open:      nullDecimalToFloatShim(b.Open),
			High:      nullDecimalToFloatShim(b.High),
			Low:       nullDecimalToFloatShim(b.Low),
			Close:     nullDecimalToFloatShim(b.Close),
			Volume:    nullDecimalToFloatShim(b.Vol),
			ChangePct: nullDecimalToFloatShim(b.ChangePct),
		})
	}
	b, err := jsonMarshal(pctx)
	if err != nil {
		return ""
	}
	return "【资料区】\n```json\n" + string(b) + "\n```"
}