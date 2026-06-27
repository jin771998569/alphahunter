// Package global holds package-level singletons used across the app.
//
// Convention: every global is prefixed `AH_` (alphahunter) to avoid
// clashing with stdlib / third-party names when imported.
//
// Initialized by the initialize/ package; do NOT touch from main().
package global

import (
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
)

var (
	// AH_CONFIG is the unmarshaled config.Config instance.
	AH_CONFIG config.Config

	// AH_VP is the Viper instance, kept for hot-reload and env-var binding.
	AH_VP *viper.Viper

	// AH_LOG is the Zap logger.
	AH_LOG *zap.Logger

	// AH_DB is the GORM handle (MySQL).
	AH_DB *gorm.DB

	// AH_REDIS is the go-redis client (cache).
	AH_REDIS *redis.Client
)