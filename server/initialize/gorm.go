package initialize

import (
	"fmt"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/global"
)

// InitGorm opens a MySQL connection via GORM and stores it on global.AH_DB.
//
// Connection pool defaults come from config.yaml (max_idle_conns /
// max_open_conns). The DSN must be in go-sql-driver/mysql format:
//
//	root:smurf@tcp(127.0.0.1:3306)/alphahunter?charset=utf8mb4&parseTime=True&loc=Local
//
// Failure here is fatal — there is no point running the app without DB.
func InitGorm() {
	cfg := global.AH_CONFIG.DB
	if cfg.DSN == "" {
		panic("db.dsn is empty in config.yaml")
	}

	gormLogLevel := logger.Info
	switch cfg.LogMode {
	case "silent":
		gormLogLevel = logger.Silent
	case "error":
		gormLogLevel = logger.Error
	case "warn":
		gormLogLevel = logger.Warn
	}

	db, err := gorm.Open(mysql.Open(cfg.DSN), &gorm.Config{
		Logger: logger.Default.LogMode(gormLogLevel),
	})
	if err != nil {
		panic(fmt.Errorf("connect mysql failed: %w", err))
	}

	sqlDB, err := db.DB()
	if err != nil {
		panic(fmt.Errorf("get sql.DB failed: %w", err))
	}
	sqlDB.SetMaxIdleConns(cfg.MaxIdleConns)
	sqlDB.SetMaxOpenConns(cfg.MaxOpenConns)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// Sanity check: ping now so a wrong DSN fails fast at boot.
	if err := sqlDB.Ping(); err != nil {
		panic(fmt.Errorf("mysql ping failed: %w", err))
	}

	global.AH_DB = db
	global.AH_LOG.Info("mysql connected",
		zap.Int("max_idle_conns", cfg.MaxIdleConns),
		zap.Int("max_open_conns", cfg.MaxOpenConns),
	)
}