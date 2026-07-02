package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service/agent"
)

// InitAgentService wires the Agent 策略问股 service (Phase G10.9).
//
// Depends on: LLM Manager (required) + MarketService (optional, for
// quote/kline context in the first message) + DB.
//
// Returns nil if LLM providers are disabled — same fail-mode as
// AnalysisService. Call order: AFTER InitLLMManager + InitAnalysisService.
func InitAgentService() *agent.Service {
	if global.AH_LLM_MGR == nil {
		global.AH_LOG.Warn("llm manager not initialized; agent service disabled")
		return nil
	}
	svc := agent.NewService(
		global.AH_DB,
		global.AH_LLM_MGR,
		global.AH_MARKET_SVC,
		global.AH_LOG,
	)
	global.AH_AGENT_SVC = svc
	global.AH_LOG.Info("agent service wired",
		zap.Int("strategies", len(agent.Strategies)),
	)
	return svc
}