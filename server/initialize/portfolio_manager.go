package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

func InitPortfolioManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("portfolio service disabled: db not initialized")
		return
	}
	global.AH_PORTFOLIO_SVC = service.NewPortfolioService(global.AH_DB)
	global.AH_LOG.Info("portfolio service wired")
}
