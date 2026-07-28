// Package initialize wires up the app's subsystems in dependency order.
//
// Order of calls from main() must be:
//
//	InitConfig → InitLogger → InitGorm → InitRedis → InitRouter (Phase G0.3)
//
// Config is first because everything else reads from global.AH_CONFIG.
// Logger is second so subsequent initializers can log progress.
package initialize

import (
	"fmt"
	"reflect"
	"strings"

	"github.com/fsnotify/fsnotify"
	"github.com/go-viper/mapstructure/v2"
	"github.com/shopspring/decimal"
	"github.com/spf13/viper"

	"alphahunter/core/secrets"
	"alphahunter/global"
)

// InitConfig loads server/config.yaml into global.AH_CONFIG and keeps
// the Viper instance on global.AH_VP for hot-reload and env-var binding.
//
// Behavior:
//   - Reads config.yaml from the working directory (cwd must be server/).
//   - Merges config.local.yaml if present (gitignored, dev overrides).
//   - Watches the file via fsnotify and re-unmarshals on change.
//   - Exposes env vars under the ALPHAHUNTER_ prefix, replacing `.` with `_`.
//
// Examples:
//
//	ALPHAHUNTER_SERVER__PORT=9000  ->  cfg.Server.Port = 9000
//	ALPHAHUNTER_DB__DSN="..."      ->  cfg.DB.DSN
//
// Note: env-var binding uses the standard Viper prefix semantics; the
// double-underscore in the env var name is preserved as a single
// underscore via the replacer below.
//
// G13.9.4: docker secrets — before reading config, we resolve any
// "<X>_FILE" env var by reading the file at <path> into <X>. This
// lets docker compose's `secrets:` mount (which puts files at
// /run/secrets/<name>) work as env overrides without changing any
// downstream code.
func InitConfig() {
	// G13.9.4: resolve <X>_FILE → <X> from /run/secrets/* first.
	// Logger isn't up yet, so we pass nil; ResolveAll falls back to
	// stderr in that case. The few missing-file warnings are useful
	// boot diagnostics regardless.
	secrets.ResolveAll(nil)

	v := viper.New()
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.AddConfigPath(".") // cwd == server/

	// Env var overrides. Nested keys: ALPHAHUNTER_<SECTION>_<FIELD>
	v.SetEnvPrefix("ALPHAHUNTER")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "__"))
	v.AutomaticEnv()

	if err := v.ReadInConfig(); err != nil {
		panic(fmt.Errorf("read config.yaml failed (cwd should be server/): %w", err))
	}

	// Optional local override (gitignored).
	v.SetConfigName("config.local")
	if err := v.MergeInConfig(); err != nil {
		// config.local.yaml is optional — only complain about non-NotFound errors.
		if _, ok := err.(viper.ConfigFileNotFoundError); !ok {
			panic(fmt.Errorf("merge config.local.yaml failed: %w", err))
		}
	}

	// G22.8: re-unmarshal with a decoder that knows how
	// to map yaml strings → shopspring/decimal.Decimal
	// (otherwise viper fails on the pankou_config.
	// imbalance_threshold / spread_widening_ratio
	// fields with the "expected a map or struct, got
	// 'string'" error). The DecodeHook signature is
	// func(from, to reflect.Type, data any) (any, error);
	// we only intercept decimal.Decimal targets.
	decimalHook := func(from, to reflect.Type, data any) (any, error) {
		if to != reflect.TypeOf(decimal.Decimal{}) {
			return data, nil
		}
		s, ok := data.(string)
		if !ok {
			return data, fmt.Errorf("decimal hook: expected string, got %T", data)
		}
		return decimal.NewFromString(s)
	}
	decOpt := func(d *mapstructure.DecoderConfig) {
		d.DecodeHook = mapstructure.ComposeDecodeHookFunc(
			d.DecodeHook,
			decimalHook,
		)
	}
	if err := v.Unmarshal(&global.AH_CONFIG, decOpt); err != nil {
		panic(fmt.Errorf("unmarshal config failed: %w", err))
	}
	global.AH_VP = v

	// Hot reload: re-unmarshal on change.
	v.WatchConfig()
	v.OnConfigChange(func(e fsnotify.Event) {
		fmt.Printf("[config] %s changed, reloading\n", e.Name)
		if err := v.Unmarshal(&global.AH_CONFIG); err != nil {
			fmt.Printf("[config] reload failed: %v\n", err)
		}
	})

	fmt.Println("[config] loaded")
}
