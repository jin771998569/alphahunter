package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitAuthManager builds the global AuthService (Phase G7.1).
//
// The service needs both *gorm.DB and config.JWT. DB is required;
// a missing DB is logged and AH_AUTH_SVC stays nil (auth routes will
// panic on nil — same pattern as other services). Sign-in / sign-up
// still works on a fresh DB because the `user` table is auto-migrated
// at boot in initialize/automigrate.
func InitAuthManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("auth service disabled: db not initialized")
		return
	}
	svc := service.NewAuthService(global.AH_DB, global.AH_CONFIG.JWT)
	global.AH_AUTH_SVC = svc
	global.AH_LOG.Info("auth service wired",
		zap.Int("jwt_expires_s", global.AH_CONFIG.JWT.ExpiresTime))
}
