// Package config holds the typed mirror of server/config.yaml.
//
// Every field is mapped via mapstructure so Viper can unmarshal
// the YAML into this struct. Keep field names snake_case to match
// the YAML keys exactly.
package config

import (
	"time"

	"github.com/shopspring/decimal"
)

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

// Auth block — Phase G7.8: optional default-admin seed for fresh DBs.
type Auth struct {
	SeedDefaultAdmin bool   `mapstructure:"seed_default_admin"`
	SeedUsername     string `mapstructure:"seed_username"`
	SeedPassword     string `mapstructure:"seed_password"`
}

// DataSource block — tushare token etc.
type DataSource struct {
	TushareToken string `mapstructure:"tushare_token"`
}

// FinancialSync tunes the bounded financial-statement backfill job.
type FinancialSync struct {
	MaxStocksPerRun int           `mapstructure:"max_stocks_per_run"`
	RequestInterval time.Duration `mapstructure:"request_interval"`
}

// LLM block — Phase G10.0. Registry of LLM providers + which one is
// the default. Only Enabled providers are constructed; DefaultProvider
// must reference an enabled one or the manager refuses to start.
//
// Provider type today:
//   - "mock"               — deterministic echo, no network
//   - "openai_compatible"  — POST /chat/completions (Bearer auth)
//
// See source/llm/manager.go for how this gets mapped.
type LLM struct {
	DefaultProvider string              `mapstructure:"default_provider"`
	Providers       []LLMProviderConfig `mapstructure:"providers"`
}

// LLMProviderConfig is one entry under llm.providers. The fields
// beyond Name/Type/Enabled are interpreted by the type-specific
// constructor (e.g. openai_compatible reads BaseURL/APIKey/Model/Timeout).
type LLMProviderConfig struct {
	Name    string `mapstructure:"name"`
	Type    string `mapstructure:"type"`
	Enabled bool   `mapstructure:"enabled"`

	// OpenAI-compatible specific (ignored for type=mock):
	BaseURL string `mapstructure:"base_url"`
	APIKey  string `mapstructure:"api_key"`
	Model   string `mapstructure:"model"`
	Timeout int    `mapstructure:"timeout"`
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

	// G14.2: distributed lock for multi-pod coordination.
	// When LockEnabled is true, every job acquires a Redis SETNX
	// lock before running; only one pod per cluster runs each
	// job per cron tick. Default false (single-pod safe).
	// LockTTL is how long the lock is held before Redis auto-
	// releases it (safety net for crashed pods); default 1h.
	LockEnabled bool          `mapstructure:"lock_enabled"`
	LockTTL     time.Duration `mapstructure:"lock_ttl"`
}

// News block (Phase G10.6). Toggles the news aggregator and (later)
// provider-specific config. Default-enabled so analysis runs get
// news context out of the box.
type News struct {
	Enabled bool `mapstructure:"enabled"`
}

// Knowledge controls the private document ingestion and lexical retrieval
// foundation used by the research agent.
type Knowledge struct {
	Enabled           bool  `mapstructure:"enabled"`
	MaxUploadBytes    int64 `mapstructure:"max_upload_bytes"`
	MaxDocumentRunes  int   `mapstructure:"max_document_runes"`
	ChunkSizeRunes    int   `mapstructure:"chunk_size_runes"`
	ChunkOverlapRunes int   `mapstructure:"chunk_overlap_runes"`
	SearchMaxResults  int   `mapstructure:"search_max_results"`
}

// Facts controls the evidence-oriented market facts read model.
type Facts struct {
	Enabled            bool          `mapstructure:"enabled"`
	MaxQueryResults    int           `mapstructure:"max_query_results"`
	StaleAfterRealtime time.Duration `mapstructure:"stale_after_realtime"`
	StaleAfterIntraday time.Duration `mapstructure:"stale_after_intraday"`
	StaleAfterDaily    time.Duration `mapstructure:"stale_after_daily"`
}

// AISelection controls the deterministic industry-first screening funnel.
// Jobs remain disabled by default until the paper-trade data quality is
// reviewed.
type AISelectionIndustry struct {
	Momentum    float64 `mapstructure:"momentum"`
	ThemeHeat   float64 `mapstructure:"theme_heat"`
	Capital     float64 `mapstructure:"capital"`
	Sentiment   float64 `mapstructure:"sentiment"`
	Prosperity  float64 `mapstructure:"prosperity"`
	Crowding    float64 `mapstructure:"crowding"`
	MinCoverage float64 `mapstructure:"min_coverage"`
}

type AISelectionFilter struct {
	MinListingDays  int     `mapstructure:"min_listing_days"`
	MinAmount20D    float64 `mapstructure:"min_amount_20d"`
	MinTurnoverRate float64 `mapstructure:"min_turnover_rate"`
	MaxTurnoverRate float64 `mapstructure:"max_turnover_rate"`
}

type AISelectionEvaluation struct {
	BenchmarkCode string `mapstructure:"benchmark_code"`
	MinSamples    int    `mapstructure:"min_samples"`
}

type AISelection struct {
	Enabled       bool                  `mapstructure:"enabled"`
	TopIndustries int                   `mapstructure:"top_industries"`
	CandidatesMax int                   `mapstructure:"candidates_max"`
	Industry      AISelectionIndustry   `mapstructure:"industry"`
	Filter        AISelectionFilter     `mapstructure:"filter"`
	Evaluation    AISelectionEvaluation `mapstructure:"evaluation"`
}

// DailyAnalysis block (Phase G10.3). Stocks is a comma-separated
// watchlist used by jobs/daily_analysis.go.
type DailyAnalysis struct {
	Stocks string `mapstructure:"stocks"`
}

// Depth block (Phase G18.8). Configures the G18 盘口 (market
// depth) polling tier.
//
// HotCodes is a static list of ts_codes that the hot tier
// (depth_poll_hot + large_order_poll_hot) treats as "always
// watch" in addition to whatever's in the per-user watchlist
// table. Useful for setting up a small set of large-cap blue
// chips (e.g. 600519.SH, 000001.SZ) that you want polled at
// the 10s tick rate even before the admin UI has been used
// to populate user watchlists.
//
// Empty list = hot tier is purely watchlist-driven (G18.0~G18.7
// behavior). HotCodes is unioned with the watchlist, not a
// replacement — having both populated is fine and gives the
// poller a wider net of "things to watch at 10s tick".
type Depth struct {
	HotCodes []string `mapstructure:"hot_codes"`
}

// PankouRetention block (Phase G18.9). Configures the
// rolling retention windows for the three G18 tables the
// pankou_housekeep cron prunes:
//
//   - DepthRetention:      how long a depth_snapshot row lives
//     before being pruned. Default 1h
//     (G18.0~G18.8 hardcoded value).
//   - CancelRetention:     how long a cancel_signal row lives
//     before being pruned. Default 24h
//     (the derived signal is short-lived
//     by nature; keeping it 7+ days
//     doesn't add signal value).
//   - LargeOrderRetention: how long a daily-aggregated
//     large_order row lives before being pruned.
//     Default 30d (institutional flow has a longer
//     tail; analysts may want 60-90d for
//     weekly/monthly review).
//   - LargeOrderPerFillRetention: how long a per-fill
//     large_order row (order_type="1min_kline", G22.1)
//     lives before being pruned. Default 7d.
//     Per-fill is high-frequency (240 bars/day × N codes)
//     so the table fills 30x+ faster than daily; a shorter
//     window keeps the index hot AND matches the actual
//     signal window (G22.1 per-fill is realtime-detection,
//     not historical pattern mining, so >7d analysis is
//     rarely useful). Set to 0 to disable per-fill pruning
//     entirely (NOT recommended — table grows unbounded).
//   - LargeOrderPerTickRetention: how long a per-tick
//     large_order row (order_type="per_tick", G22.10)
//     lives before being pruned. Default 1d.
//     Per-tick is the highest-frequency path: hundreds of
//     ticks/minute for hot codes (3s tick × ~100 cycles
//     dedupe window). A 1d window keeps the table under
//     100k rows for a typical 50-code hot set, which is
//     the "realtime signal" sweet spot — longer retention
//     is rarely useful because per-tick is detection, not
//     pattern mining. Operators who want a 7d backfill
//     set 168h; the 0-or-explicit rule applies (0 =
//     skip the per-tick prune, NOT recommended).
//
// Override pattern: set in config.yaml's `pankou_retention:`
// block; the cron reads via global.AH_CONFIG at registration
// time so a config reload + cron restart picks up new
// values. No re-deploy needed for tuning.
//
// Validation: a retention value <= 0 is invalid and will
// fail config load (mapstructure decoder returns the
// default; if the operator explicitly sets a 0, the
// housekeeping tick will log a warn and skip that table
// rather than wiping it).
type PankouRetention struct {
	DepthRetention             time.Duration `mapstructure:"depth_retention"`
	CancelRetention            time.Duration `mapstructure:"cancel_retention"`
	LargeOrderRetention        time.Duration `mapstructure:"large_order_retention"`
	LargeOrderPerFillRetention time.Duration `mapstructure:"large_order_perfill_retention"`
	LargeOrderPerTickRetention time.Duration `mapstructure:"large_order_pertick_retention"`
}

// PankouConfig block (G20.3 cleanup + G22.8). Configures
// the G18.10 derived-signal computation parameters and
// the G18.5 poller timeouts that were hardcoded in the
// service / job layer.
//
// All 10 fields are 0-or-explicit: a value of 0 (or empty
// for the thresholds) means "use the G18.10a/G18.5 hardcoded
// default" — same as the G20.3 cleanup SpreadWindow rule.
//
// Override pattern: set in config.yaml's `pankou_config:`
// block; values are read at boot via global.AH_CONFIG
// and passed to NewOrderBookImbalanceService /
// NewSpreadSignalService / DepthPollHot etc. No
// re-deploy needed for tuning — just a config edit +
// restart.
//
// ## Signal thresholds (G18.10a derived-signal params)
//
//   - ImbalanceThreshold:  the |imbalance| magnitude that
//     fires an imbalance_buy_extreme / imbalance_sell_extreme
//     row. Default "0.7" (decimal-string; 70% book tilt).
//     Lower (e.g. "0.5") → more signals, more noise.
//
//   - SpreadWideningRatio: the curr/baseline spread ratio
//     that fires a spread_widening row. Default "1.5"
//     (1.5x the 5min rolling baseline). Lower (e.g. "1.2")
//     → more signals.
//
//   - DedupSeconds: the lookback window for the
//     "skip if a recent row exists" check. Used by
//     imbalance + book_lock (both share the same
//     per-tick dedup). Default 30. Matches the 10s
//     hot-tier tick cadence (~3 ticks before re-fire).
//
// ## Poller timeouts (G18.5 two-tier pollers)
//
//   - DepthHotTimeout / DepthColdTimeout: cap on a single
//     hot/cold tier tick. Default 90s / 30m. See
//     server/jobs/depth_poll.go header for the
//     worst-case math (100 codes × ~500ms = 50-100s).
//
//   - DepthRequestTimeout: cap on each individual
//     source.FetchDepth HTTP call. Default 5s. Short
//     enough that a single hung upstream doesn't stall
//     the whole tick.
//
//   - LargeOrderHotTimeout / LargeOrderColdTimeout:
//     same shape as depth (60s / 30m default).
//
//   - LargeOrderRequestTimeout: 5s default.
//
// Validation: each service / job constructor enforces
// the "0 = use default" rule and clamps sub-1s values
// to a 1s minimum. Setting a value < 1s does NOT crash
// — it falls back to the documented default and a
// debug log line is emitted.
type PankouConfig struct {
	// Signal thresholds (G18.10a)
	ImbalanceThreshold  decimal.Decimal `mapstructure:"imbalance_threshold"`
	SpreadWideningRatio decimal.Decimal `mapstructure:"spread_widening_ratio"`
	DedupSeconds        int             `mapstructure:"dedup_seconds"`

	// Depth poller timeouts (G18.5)
	DepthHotTimeout     time.Duration `mapstructure:"depth_hot_timeout"`
	DepthColdTimeout    time.Duration `mapstructure:"depth_cold_timeout"`
	DepthRequestTimeout time.Duration `mapstructure:"depth_request_timeout"`

	// Large order poller timeouts (G18.5)
	LargeOrderHotTimeout     time.Duration `mapstructure:"large_order_hot_timeout"`
	LargeOrderColdTimeout    time.Duration `mapstructure:"large_order_cold_timeout"`
	LargeOrderRequestTimeout time.Duration `mapstructure:"large_order_request_timeout"`

	// G20.3 cleanup: spread_widening rolling baseline
	SpreadWindow time.Duration `mapstructure:"spread_window"`

	// G22.1: large_order source selector. Valid values:
	//   "daily"   — G18.1 fflow/daykline/get (4 rows/code/day,
	//               order_type ∈ {主力,大单,中单,小单}). G18.5
	//               default. Daily-aggregated, no minute-level
	//               insight.
	//   "perfill" — G22.1 push2his kline/get klt=1 (~240
	//               rows/code/day, order_type = "1min_kline").
	//               Minute-level granularity, filter threshold
	//               50 万. 240x finer than daily.
	//   "hybrid"  — both paths run, both upsert into the same
	//               table. Daily rows have HH:MM=00:00; per-fill
	//               rows have HH:MM=09:30+, so they coexist by
	//               order_type. Useful for "daily context + live
	//               detection" until operator picks one.
	// Empty / unknown / unparseable = "perfill" (G22.8 0-or-
	// explicit rule: a missing key falls back to the documented
	// default). Operators opt OUT of daily by setting
	// "perfill"; opt IN to daily by setting "daily".
	LargeOrderSource string `mapstructure:"large_order_source"`
}

// WS block (Phase G13.2). Tunes the WebSocket market-data hub.
//
// Hub is built unconditionally at boot when WS.Enabled is true (no
// graceful shutdown concern for v1 — the runloop exits on ctx
// cancel and WritePumps get a connection close).
type WS struct {
	Enabled          bool          `mapstructure:"enabled"`
	PushInterval     time.Duration `mapstructure:"push_interval"`
	FetchTimeout     time.Duration `mapstructure:"fetch_timeout"`
	TradingHoursOnly bool          `mapstructure:"trading_hours_only"`

	// G14.1: message-bus wiring for multi-pod deployments.
	// BusType "inmemory" → process-local pub/sub (default; G13.2
	// behavior, unchanged). "redis" → fan out across pods via
	// Redis pub/sub on the same channel name.
	BusType    string `mapstructure:"bus_type"`
	BusChannel string `mapstructure:"bus_channel"`
}

// NotifyChannel is one enabled webhook target. Empty WebhookURL
// disables the channel at boot (returned channels slice filters it).
//
// Extra holds type-specific fields (bot_token for telegram, smtp_*
// for email, channel for slack) — keeps the schema flat without
// one struct per channel type. Empty string is fine for unused keys.
type NotifyChannel struct {
	Name       string            `mapstructure:"name"`
	Type       string            `mapstructure:"type"` // wechat / feishu / telegram / discord / slack / email
	WebhookURL string            `mapstructure:"webhook_url"`
	Enabled    bool              `mapstructure:"enabled"`
	Extra      map[string]string `mapstructure:"extra"`
}

// Notify block (Phase G10.3). Registry of push channels.
type Notify struct {
	Channels []NotifyChannel `mapstructure:"channels"`
}

// Forecast block (Phase G13.3). Drives initialize/forecast_manager.go.
//
// Runtime selects the inference backend:
//   - "static" — deterministic in-process double (default build). No
//     model artifact needed; every prediction returns the neutral
//     StaticRuntime result. Good for dev / smoke / CI.
//   - "onnx"   — real ONNX Runtime Go adapter. Only usable on a binary
//     built with `-tags onnxruntime`; otherwise the service stays
//     disabled (handlers 503) because NewONNXRuntime returns
//     ErrRuntimeUnavailable in the default build.
//
// FeatureNames is the ordered input contract; it must match the trained
// artifact's input dimension when Runtime="onnx". Leave empty to let the
// service fall back to its built-in 6-feature default set.
type Forecast struct {
	Enabled           bool     `mapstructure:"enabled"`
	Runtime           string   `mapstructure:"runtime"`
	ModelName         string   `mapstructure:"model_name"`
	Version           string   `mapstructure:"version"`
	Horizon           int      `mapstructure:"horizon"`
	ArtifactPath      string   `mapstructure:"artifact_path"`
	SharedLibraryPath string   `mapstructure:"shared_library_path"`
	InputName         string   `mapstructure:"input_name"`
	OutputName        string   `mapstructure:"output_name"`
	OutputSize        int      `mapstructure:"output_size"`
	FeatureNames      []string `mapstructure:"feature_names"`
}

// Metrics block (Phase G13.6). Toggles the Prometheus /metrics
// scrape endpoint and the HTTP request counter / latency middleware.
//
// When Enabled=false the /metrics route is not registered and the
// HTTPMiddleware is not added to the engine — there is no runtime
// cost on the hot path beyond the gin.HandlerFunc check.
//
// Path is the URL the scrape endpoint is mounted on. Defaults to
// "/metrics" if empty. Use a non-guessable path (e.g. "/_internal/metrics")
// if you don't want to expose it on the public listener.
type Metrics struct {
	Enabled bool   `mapstructure:"enabled"`
	Path    string `mapstructure:"path"`
}

// RateLimit block (Phase G22.6). Per-IP token-bucket rate limiter
// applied to all HTTP routes via middleware.RateLimit().
//
// Design notes:
//
//   - Per-IP bucket map in memory; multi-pod deployments each
//     have their own bucket (so per-pod rate is the configured
//     rate, not divided across pods). For shared cross-pod
//     limiting, swap the bucket store to Redis later (G22.6
//     leaves that as a future extension; current scope is
//     single-pod / dev).
//   - 0-or-explicit rule (G22.8): RequestsPerSecond = 0 OR
//     Burst = 0 means "disabled" (the middleware becomes a
//     no-op). The router skips the wire entirely.
//   - ExcludePaths: routes that bypass the limiter regardless
//     of IP. Defaults to ["/health", "/metrics"] (covered by
//     the G13.6.1 / G13.9.5 metrics + readiness patterns). WS
//     upgrades aren't a normal HTTP request and are already
//     handled by the HTTPMiddleware exclusion; /ws/* paths
//     don't reach this middleware because Gin's WebSocket
//     handler hijacks the connection before any middleware.
//   - Allowed requests get the standard X-RateLimit-* response
//     headers (limit, remaining, reset) so clients can self-
//     pace without retry storms.
//   - Rejected requests return 429 Too Many Requests with a
//     short JSON body explaining the limit (and a Retry-After
//     header set to the bucket's refill-time-to-1-token).
//
// Defaults (0-or-explicit rule):
//
//	requests_per_second: 0  → disabled
//	burst:               0  → disabled
//	exclude_paths:       [] → no extra exclusions
//
// Typical dev config: 10 req/s + 20 burst. Typical prod config:
// 50 req/s + 100 burst (nginx front + multi-pod tolerates more).
type RateLimit struct {
	Enabled           bool     `mapstructure:"enabled"`
	RequestsPerSecond float64  `mapstructure:"requests_per_second"`
	Burst             int      `mapstructure:"burst"`
	ExcludePaths      []string `mapstructure:"exclude_paths"`
}

// Config is the top-level struct that mirrors config.yaml.
type Config struct {
	Server          Server          `mapstructure:"server"`
	Log             Log             `mapstructure:"log"`
	DB              DB              `mapstructure:"db"`
	Redis           Redis           `mapstructure:"redis"`
	JWT             JWT             `mapstructure:"jwt"`
	Auth            Auth            `mapstructure:"auth"`
	DataSource      DataSource      `mapstructure:"data_source"`
	FinancialSync   FinancialSync   `mapstructure:"financial_sync"`
	LLM             LLM             `mapstructure:"llm"`
	Scheduler       Scheduler       `mapstructure:"scheduler"`
	News            News            `mapstructure:"news"`
	Knowledge       Knowledge       `mapstructure:"knowledge"`
	Facts           Facts           `mapstructure:"facts"`
	AISelection     AISelection     `mapstructure:"ai_selection"`
	Notify          Notify          `mapstructure:"notify"`
	DailyAnalysis   DailyAnalysis   `mapstructure:"daily_analysis"`
	WS              WS              `mapstructure:"ws"`
	Forecast        Forecast        `mapstructure:"forecast"`
	Metrics         Metrics         `mapstructure:"metrics"`
	Depth           Depth           `mapstructure:"depth"`
	RateLimit       RateLimit       `mapstructure:"rate_limit"`
	PankouRetention PankouRetention `mapstructure:"pankou_retention"`
	PankouConfig    PankouConfig    `mapstructure:"pankou_config"`
}
