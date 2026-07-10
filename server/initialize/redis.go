package initialize

import (
	"context"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/global"
)

// InitRedis opens a go-redis client and stores it on global.AH_REDIS.
//
// Unlike MySQL, Redis is treated as a soft dependency — if it is not
// reachable at boot we log a warning but keep running. The app must
// degrade gracefully (cache miss → DB hit) when Redis is down.
func InitRedis() {
	cfg := global.AH_CONFIG.Redis

	rdb := redis.NewClient(&redis.Options{
		Addr:         cfg.Addr,
		Password:     cfg.Password,
		DB:           cfg.DB,
		DialTimeout:  3 * time.Second,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := rdb.Ping(ctx).Err(); err != nil {
		global.AH_LOG.Warn("redis ping failed (continuing without cache)",
			zap.String("addr", cfg.Addr),
			zap.Error(err),
		)
	} else {
		global.AH_LOG.Info("redis connected", zap.String("addr", cfg.Addr))
	}

	global.AH_REDIS = rdb

	// Phase G13.6.2: wire go-redis pool stats into the Prometheus
	// registry (redis_pool_* series). Gated on
	// config.metrics.enabled so the hot path has zero overhead
	// when metrics are off — the collector isn't registered, so
	// promhttp never reaches it.
	//
	// Soft dependency: Redis init never panics on a ping failure,
	// so we register the pool collector regardless of whether the
	// server is reachable. The collector reads PoolStats() at
	// scrape time and will publish zeros until the first real
	// op — which is exactly what dashboards want.
	if global.AH_CONFIG.Metrics.Enabled {
		if _, err := metrics.RegisterRedisPoolStats(rdb); err != nil {
			global.AH_LOG.Warn("register redis pool stats collector failed",
				zap.String("addr", cfg.Addr),
				zap.Error(err),
			)
		}
	}
}
