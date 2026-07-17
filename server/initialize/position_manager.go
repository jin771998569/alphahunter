package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

func InitPositionManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("position service disabled: db not initialized")
		return
	}
	global.AH_POSITION_SVC = service.NewPositionService(global.AH_DB)
	global.AH_LOG.Info("position service wired")
}
