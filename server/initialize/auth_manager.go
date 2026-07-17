package initialize

import (
	"context"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// InitAuthManager builds the global AuthService (Phase G7.1).
//
// The service needs both *gorm.DB and config.JWT. DB is required;
// a missing DB is logged and AH_AUTH_SVC stays nil (auth routes will
// panic on nil — same pattern as other services). Sign-in / sign-up
// still works on a fresh DB because the `user` table is auto-migrated
// at boot in initialize/automigrate.
//
// G7.8: optionally seed a default admin when the user table is empty
// (gated by config.auth.seed_default_admin). The default credentials
// are a known-weak pair — production deployments MUST set
// seed_default_admin=false or override seed_password to something
// strong. The seed path logs a loud warning so a default-credential
// install doesn't sneak into prod unnoticed.
func InitAuthManager() {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("auth service disabled: db not initialized")
		return
	}
	svc := service.NewAuthService(global.AH_DB, global.AH_CONFIG.JWT)
	global.AH_AUTH_SVC = svc
	global.AH_LOG.Info("auth service wired",
		zap.Int("jwt_expires_s", global.AH_CONFIG.JWT.ExpiresTime))

	seedDefaultAdmin(svc, global.AH_DB, global.AH_CONFIG.Auth)
}

// seedDefaultAdmin creates the configured default user when no user
// rows exist. Idempotent: re-running on a populated DB is a no-op.
// The seed goes through AuthService.Signup so it benefits from the
// same validation + unique-index handling as user-driven signups.
func seedDefaultAdmin(svc *service.AuthService, db *gorm.DB, cfg config.Auth) {
	if !cfg.SeedDefaultAdmin {
		return
	}
	if cfg.SeedUsername == "" || cfg.SeedPassword == "" {
		global.AH_LOG.Warn("auth.seed_default_admin=true but username/password empty, skipping",
			zap.String("username", cfg.SeedUsername))
		return
	}
	var count int64
	if err := db.Model(&model.User{}).Count(&count).Error; err != nil {
		global.AH_LOG.Warn("seed_default_admin: count users failed, skipping", zap.Error(err))
		return
	}
	if count > 0 {
		// user 表非空 = 已有用户，不 seed（避免覆盖既有 admin）
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if _, err := svc.Signup(ctx, service.SignupRequest{
		Username: cfg.SeedUsername,
		Password: cfg.SeedPassword,
	}); err != nil {
		global.AH_LOG.Error("seed_default_admin: signup failed", zap.Error(err))
		return
	}
	// 醒目 warn（非 error）：确保部署日志被 grep 时一眼看到
	global.AH_LOG.Warn("⚠ seed_default_admin: created default user — CHANGE THE PASSWORD IN PROD",
		zap.String("username", cfg.SeedUsername),
	)
}
