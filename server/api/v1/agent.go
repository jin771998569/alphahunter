package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/service/agent"
)

// AgentChatRequest is the body of POST /api/v1/agent/chat.
type AgentChatRequest struct {
	Strategy       string `json:"strategy"`
	TSCode         string `json:"ts_code"`
	Message        string `json:"message"`
	ConversationID uint64 `json:"conversation_id,omitempty"`
	Provider       string `json:"provider,omitempty"`
}

// AgentChatResponse wraps the agent chat reply + updated history.
type AgentChatResponse struct {
	agent.ChatResponse
}

// AgentChatHandler serves POST /api/v1/agent/chat.
//
// Behavior:
//   - First turn: pass ConversationID=0; the service creates a new row.
//   - Subsequent turns: pass the ConversationID returned earlier to
//     continue the conversation.
//   - Strategy is required; see service/agent.Strategies for the
//     full list.
func AgentChatHandler(c *gin.Context) {
	svc := mustAgentSvc(c)
	if svc == nil {
		return
	}
	var req AgentChatRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid json body: "+err.Error()))
		return
	}
	resp, err := svc.Chat(c.Request.Context(), agent.ChatRequest{
		Strategy:       req.Strategy,
		TSCode:         req.TSCode,
		Message:        req.Message,
		ConversationID: req.ConversationID,
		Provider:       req.Provider,
	})
	if err != nil {
		writeServiceError(c, "AgentChat", err)
		return
	}
	c.JSON(http.StatusOK, AgentChatResponse{*resp})
}

// GetAgentConversationHandler serves GET /api/v1/agent/:id.
func GetAgentConversationHandler(c *gin.Context) {
	svc := mustAgentSvc(c)
	if svc == nil {
		return
	}
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("id must be uint"))
		return
	}
	conv, err := svc.GetByID(c.Request.Context(), id)
	if err != nil {
		writeServiceError(c, "GetAgentConversation", err)
		return
	}
	c.JSON(http.StatusOK, conv)
}

// ListAgentConversationsHandler serves GET /api/v1/agent.
//
// Query params:
//
//	ts_code — exact match filter
//	limit   — 1..100, default 20
func ListAgentConversationsHandler(c *gin.Context) {
	svc := mustAgentSvc(c)
	if svc == nil {
		return
	}
	limit, _, err := parseLimitOffset(c, 20, 100)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.ListConversations(c.Request.Context(), c.Query("ts_code"), limit)
	if err != nil {
		writeServiceError(c, "ListAgentConversations", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": rows, "limit": limit})
}

// ListStrategiesHandler serves GET /api/v1/agent/strategies.
//
// Returns the registered strategy names + descriptions so the frontend
// can render a strategy picker without hardcoding.
func ListStrategiesHandler(c *gin.Context) {
	type entry struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	out := make([]entry, 0, len(agent.Strategies))
	for _, s := range agent.Strategies {
		out = append(out, entry{Name: s.Name, Description: s.Description})
	}
	c.JSON(http.StatusOK, gin.H{"items": out})
}

// mustAgentSvc returns the global Agent Service or 503 if it's nil.
func mustAgentSvc(c *gin.Context) *agent.Service {
	if global.AH_AGENT_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("agent service not initialized (check llm.providers in config)"))
		return nil
	}
	return global.AH_AGENT_SVC
}