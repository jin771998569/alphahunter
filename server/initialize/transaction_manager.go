package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

func InitTransactionManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("transaction service disabled: db not initialized")
		return
	}
	global.AH_TRANSACTION_SVC = service.NewTransactionService(global.AH_DB)
	global.AH_LOG.Info("transaction service wired")
}
