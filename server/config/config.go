// Package config holds the typed mirror of server/config.yaml.
//
// Every field is mapped via mapstructure so Viper can unmarshal
// the YAML into this struct. Keep field names snake_case to match
// the YAML keys exactly.
package config

// Server is the HTTP server block.
type Server struct {
	Host        string   `mapstructure:"host"`
	Port        int      `mapstructure:"port"`
	Mode        string   `mapstructure:"mode"`
	CORSOrigins []string `mapstructure:"cors_origins"`
}

// Log is the zap logger block.
type Log struct {
	Level    string `mapstructure:"level"`
	Format   string `mapstructure:"format"`
	Director string `mapstructure:"director"`
}

// DB is the GORM block.
type DB struct {
	Type         string `mapstructure:"type"`
	DSN          string `mapstructure:"dsn"`
	MaxIdleConns int    `mapstructure:"max_idle_conns"`
	MaxOpenConns int    `mapstructure:"max_open_conns"`
	LogMode      string `mapstructure:"log_mode"`
}

// Redis is the go-redis client block.
type Redis struct {
	Addr     string `mapstructure:"addr"`
	Password string `mapstructure:"password"`
	DB       int    `mapstructure:"db"`
}

// JWT block — placeholder, populated in a later phase.
type JWT struct {
	SigningKey  string `mapstructure:"signing_key"`
	ExpiresTime int    `mapstructure:"expires_time"`
	Issuer      string `mapstructure:"issuer"`
}

// DataSource block — tushare token etc.
type DataSource struct {
	TushareToken string `mapstructure:"tushare_token"`
}

// SchedulerJob is one registered job entry. Spec is a 5- or 6-field
// cron expression (with seconds, since robfig/cron is configured with
// WithSeconds()). Enabled=false skips registration entirely.
type SchedulerJob struct {
	Name    string `mapstructure:"name"`
	Spec    string `mapstructure:"spec"`
	Enabled bool   `mapstructure:"enabled"`
}

// Scheduler block — drives core/scheduler.go at boot.
type Scheduler struct {
	Enabled       bool           `mapstructure:"enabled"`
	Timezone      string         `mapstructure:"timezone"`
	WarmupOnStart bool           `mapstructure:"warmup_on_start"`
	Jobs          []SchedulerJob `mapstructure:"jobs"`
}

// Config is the top-level struct that mirrors config.yaml.
type Config struct {
	Server     Server     `mapstructure:"server"`
	Log        Log        `mapstructure:"log"`
	DB         DB         `mapstructure:"db"`
	Redis      Redis      `mapstructure:"redis"`
	JWT        JWT        `mapstructure:"jwt"`
	DataSource DataSource `mapstructure:"data_source"`
	Scheduler  Scheduler  `mapstructure:"scheduler"`
}