package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitTechAnalysisService wires the TechAnalysisService (Phase G11.4).
// Returns the service so main.go can chain calls.
//
// Call order: AFTER InitSourceManager (so MarketService is wired) and
// AFTER InitGorm (so db handle is available). The service has no
// dependency on the LLM Manager — it's a pure indicator pipeline, so
// it works even with no LLM providers configured.
func InitTechAnalysisService() *service.TechAnalysisService {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; tech analysis service disabled")
		return nil
	}
	if global.AH_MARKET_SVC == nil {
		global.AH_LOG.Warn("market service not initialized; tech analysis service disabled")
		return nil
	}
	svc := service.NewTechAnalysisService(
		global.AH_DB,
		global.AH_MARKET_SVC,
		global.AH_LOG,
	)
	global.AH_TECH_SVC = svc
	global.AH_LOG.Info("tech analysis service wired",
		zap.String("phase", "G11.4"),
	)
	return svc
}