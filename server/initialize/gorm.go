package initialize

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	goMysql "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/core/metrics"
	"alphahunter/global"
)

// InitGorm opens a MySQL connection via GORM and stores it on global.AH_DB.
//
// Two phases:
//
//  1. ensureDatabase: connect to MySQL WITHOUT a target database
//     and run `CREATE DATABASE IF NOT EXISTS`. This makes the
//     bootstrap idempotent — owner can wipe the data directory and
//     the app brings the schema back on next boot.
//  2. gorm.Open on the full DSN + pool tuning + ping sanity check.
//
// The DSN must be in go-sql-driver/mysql format:
//
//	root:smurf@tcp(127.0.0.1:3306)/alphahunter?charset=utf8mb4&parseTime=True&loc=Local
//
// Failure here is fatal — there is no point running the app without DB.
func InitGorm() {
	cfg := global.AH_CONFIG.DB
	if cfg.DSN == "" {
		panic("db.dsn is empty in config.yaml")
	}

	// Phase 1: ensure database exists. No-op if it does.
	if err := ensureDatabase(cfg.DSN); err != nil {
		panic(fmt.Errorf("ensure database failed: %w", err))
	}

	// Phase 2: open GORM with the full DSN.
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

	// Phase G13.6.2: wire database/sql pool stats into the
	// Prometheus registry (go_sql_* series). Gated on
	// config.metrics.enabled so the hot path has zero overhead
	// when metrics are off — the collector isn't registered, so
	// promhttp never reaches it.
	if global.AH_CONFIG.Metrics.Enabled {
		dbName := dbNameFromDSN(cfg.DSN)
		if _, err := metrics.RegisterDBStats(sqlDB, dbName); err != nil {
			// Registration-time error here means InitGorm was
			// called twice, which is a programming error. Log a
			// warning and continue — a missing pool metric is
			// strictly worse than a panic, but not catastrophic.
			global.AH_LOG.Warn("register db stats collector failed",
				zap.String("db_name", dbName),
				zap.Error(err),
			)
		}
	}
}

// dbNameFromDSN extracts the database name from a go-sql-driver
// DSN. Used as the "db_name" label value on go_sql_* metrics so
// dashboards can distinguish alphahunter's MySQL pool from other
// services that may share a Prometheus instance.
//
// Returns "" if the DSN can't be parsed — the collector still
// works with an empty label, dashboards just see a single bucket.
func dbNameFromDSN(dsn string) string {
	cfg, err := goMysql.ParseDSN(dsn)
	if err != nil {
		return ""
	}
	return cfg.DBName
}

// ensureDatabase parses the DSN, opens a connection WITHOUT a
// target database, and runs `CREATE DATABASE IF NOT EXISTS` so the
// full-DSN GORM connection below has somewhere to land.
//
// Idempotent. Safe to run on every boot — MySQL no-ops if the DB
// exists. We log info on first creation, silent no-op otherwise.
//
// Failure modes:
//   - DSN unparseable: bubbles up as a wrapped error.
//   - MySQL unreachable: bubbles up as a wrapped error (panic).
//   - User lacks CREATE privilege: bubbles up; in practice alphahunter
//     uses `root` locally so this is moot. If the operator wants
//     to skip auto-create, they can set db.skip_init: true (not
//     implemented yet — open an issue if needed).
func ensureDatabase(dsn string) error {
	cfg, err := goMysql.ParseDSN(dsn)
	if err != nil {
		return fmt.Errorf("parse dsn: %w", err)
	}
	if cfg.DBName == "" {
		return fmt.Errorf("dsn has no database name; cannot auto-create")
	}
	dbName := cfg.DBName

	// Strip the DBName so the connection lands on the server, not a
	// specific schema.
	cfg.DBName = ""
	bootstrapDSN := cfg.FormatDSN()

	conn, err := sql.Open("mysql", bootstrapDSN)
	if err != nil {
		return fmt.Errorf("open bootstrap conn: %w", err)
	}
	defer conn.Close()

	// Tight timeout — bootstrap should be near-instant.
	conn.SetConnMaxLifetime(10 * time.Second)

	if err := conn.Ping(); err != nil {
		return fmt.Errorf("ping mysql server: %w", err)
	}

	// Backtick the db name to handle hyphenated / reserved identifiers.
	// Standard alphahunter DB names (alphahunter, aiops_guard, etc.)
	// are safe but quoting is cheap insurance.
	stmt := fmt.Sprintf(
		"CREATE DATABASE IF NOT EXISTS `%s` CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci",
		strings.ReplaceAll(dbName, "`", "``"),
	)
	if _, err := conn.Exec(stmt); err != nil {
		return fmt.Errorf("create database %q: %w", dbName, err)
	}
	global.AH_LOG.Info("database ensured",
		zap.String("db_name", dbName),
		zap.String("charset", "utf8mb4"),
		zap.String("collation", "utf8mb4_unicode_ci"),
	)
	return nil
}