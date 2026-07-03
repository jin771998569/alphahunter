package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitAnalysisService wires the AnalysisService (Phase G10.2). Returns
// nil + nil if LLM Manager isn't initialized — that means no providers
// are enabled in config, and any analysis call would fail anyway.
//
// Call order: AFTER InitSourceManager (so MarketService is available)
// and AFTER InitLLMManager (so the LLM Manager is available) and
// AFTER InitTechAnalysisService (Phase G11.6, optional dep).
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
		global.AH_NEWS_AGG, // Phase G10.6
		global.AH_TECH_SVC, // Phase G11.6 (optional; nil-safe)
		global.AH_LOG,
	)
	global.AH_ANALYSIS_SVC = svc
	global.AH_LOG.Info("analysis service wired",
		zap.Bool("tech_analysis", global.AH_TECH_SVC != nil),
	)
	return svc
}