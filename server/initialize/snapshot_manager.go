package initialize

import (
	"alphahunter/global"
	"alphahunter/service"
)

func InitSnapshotManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("snapshot service disabled: db not initialized")
		return
	}
	// SnapshotService 依赖 PositionService（Take 时复用其 Summary 聚合）；
	// 后者没 wire 上时 snapshot 同样 disable。
	if global.AH_POSITION_SVC == nil {
		global.AH_LOG.Warn("snapshot service disabled: position service not wired")
		return
	}
	global.AH_SNAPSHOT_SVC = service.NewSnapshotService(global.AH_DB, global.AH_POSITION_SVC)
	global.AH_LOG.Info("snapshot service wired")
}
