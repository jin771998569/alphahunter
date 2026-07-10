package metrics

import (
	"database/sql"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
)

// RegisterDBStats wires the standard database/sql pool collector
// against the package-level Registry.
//
// Alphahunter uses GORM but the pool lives on the underlying
// *sql.DB (gorm.DB.DB() exposes it). The collector reads
// sql.DB.Stats() at scrape time and emits the go_sql_* series:
//
//	go_sql_max_open_connections    gauge   {db_name}
//	go_sql_open_connections        gauge   {db_name}
//	go_sql_in_use_connections      gauge   {db_name}
//	go_sql_idle_connections        gauge   {db_name}
//	go_sql_wait_count_total        counter {db_name}
//	go_sql_wait_duration_seconds_total  counter {db_name}
//	go_sql_max_idle_closed_total   counter {db_name}
//	go_sql_max_idle_time_closed_total  counter {db_name}
//	go_sql_max_lifetime_closed_total   counter {db_name}
//
// The "db_name" label lets dashboards distinguish alphahunter from
// other services that may share a Prometheus instance — pass the
// database name (or any stable identifier) at registration time.
//
// Returns the registered Collector so the caller (or tests) can
// Unregister it. Returns an error if the collector is already
// registered — a programming error (InitGorm must run only once),
// not a runtime condition callers should swallow.
//
// Idempotency / gating: RegisterDBStats has no internal "enabled"
// flag. The caller (initialize/gorm.go) gates on
// config.metrics.enabled so the hot path has zero overhead when
// metrics are off — the collector simply isn't registered, so
// promhttp never reaches it.
func RegisterDBStats(db *sql.DB, dbName string) (prometheus.Collector, error) {
	c := collectors.NewDBStatsCollector(db, dbName)
	if err := Registry.Register(c); err != nil {
		return nil, err
	}
	return c, nil
}
