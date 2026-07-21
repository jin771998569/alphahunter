package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitChipService wires the ChipService (Phase G16.2). Returns the
// service so main.go can chain calls and tests can call directly
// without going through the global.
//
// Call order: AFTER InitGorm (so db handle is available). The
// service has no dependency on the source manager or the LLM
// manager — it reads kline_daily directly from the DB and writes
// chip_distribution_results. Independence from the source layer
// is the point: chip calculation is a pure transformation of data
// we already have, no live fetches required.
func InitChipService() *service.ChipService {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; chip service disabled")
		return nil
	}
	svc := service.NewChipService(global.AH_DB, global.AH_LOG)
	global.AH_CHIP_SVC = svc
	global.AH_LOG.Info("chip service wired",
		zap.String("phase", "G16.2"),
	)
	return svc
}
