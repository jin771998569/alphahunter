package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

// InitAnalysisService wires the AnalysisService (Phase G10.2). Returns
// nil + nil if LLM Manager isn't initialized — that means no providers
// are enabled in config, and any analysis call would fail anyway.
//
// Call order: AFTER InitSourceManager (so MarketService is available)
// and AFTER InitLLMManager (so the LLM Manager is available).
//
// Failure mode: missing dependencies panic at boot. We don't want a
// half-wired app where the first POST /analyses request blows up far
// from the root cause.
func InitAnalysisService() *service.AnalysisService {
	if global.AH_LLM_MGR == nil {
		global.AH_LOG.Warn("llm manager not initialized; analysis service disabled")
		return nil
	}
	svc := service.NewAnalysisService(
		global.AH_DB,
		global.AH_LLM_MGR,
		global.AH_MARKET_SVC,
		nil, // NewsProvider: wired in G10.6
		global.AH_LOG,
	)
	global.AH_ANALYSIS_SVC = svc
	global.AH_LOG.Info("analysis service wired")
	return svc
}