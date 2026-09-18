package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitMarketFactsService wires the evidence-oriented fact query service.
// It remains disabled when the feature flag or database is unavailable.
func InitMarketFactsService() *service.MarketFactsService {
	global.AH_MARKET_FACTS_SVC = nil
	if !global.AH_CONFIG.Facts.Enabled {
		if global.AH_LOG != nil {
			global.AH_LOG.Info("market facts service disabled by config", zap.String("phase", "G23.1"))
		}
		return nil
	}
	if global.AH_DB == nil {
		if global.AH_LOG != nil {
			global.AH_LOG.Warn("market facts service disabled: db not initialized")
		}
		return nil
	}
	global.AH_MARKET_FACTS_SVC = service.NewMarketFactsService(global.AH_DB, global.AH_CONFIG.Facts, global.AH_LOG)
	if global.AH_LOG != nil {
		global.AH_LOG.Info("market facts service wired", zap.String("phase", "G23.1"))
	}
	return global.AH_MARKET_FACTS_SVC
}
