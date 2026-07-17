package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

func InitWatchlistManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("watchlist service disabled: db not initialized")
		return
	}
	global.AH_WATCHLIST_SVC = service.NewWatchlistService(global.AH_DB)
	global.AH_LOG.Info("watchlist service wired")
}
