package source

import (
	"context"
	"errors"
	"fmt"
	"time"

	"go.uber.org/zap"

	"alphahunter/core/metrics"
	"alphahunter/model"
)

// Compile-time check that *Manager satisfies the Source interface.
// Without this, adding a new method to Source would silently leave
// Manager with a missing method — callers like jobs/dispatch.go that
// take a Source parameter would either fail to compile (if Manager
// is passed directly) or, worse, fail at runtime when a job calls
// src.NewMethod(...) on the manager and gets a nil method value.
//
// G18.7: this was added after discovering that
// `DepthPollHot(svc, sig, primary, ...)` passed the primary
// source (tencent, which doesn't implement FetchDepth) and the
// dispatch silently hit the not-implemented branch every 10s
// tick. Passing `deps.Mgr` (the manager) and verifying it
// still satisfies Source is the safer pattern.
var _ Source = (*Manager)(nil)

// Manager holds a primary Source and an ordered list of fallback
// Sources. Higher-level callers (service / jobs / api) only ever see
// the Manager; they don't know which provider actually served them.
//
// Strategy:
//   - All Fetch* calls go to the primary first.
//   - On IsTransient(err) failure, the manager walks the fallback list
//     in order, returning the first successful result.
//   - On permanent failure (ErrNoData / ErrNotImplemented) the primary
//     error is returned — fallback won't help.
//
// Concurrency: Manager is safe for concurrent use. Each call uses its
// own context and the underlying Sources are expected to be thread-safe.
type Manager struct {
	primary  Source
	fallback []Source
	log      *zap.Logger
}

// NewManager builds a Manager with one primary source and N fallbacks.
// At minimum, primary must be non-nil; fallbacks may be empty.
func NewManager(primary Source, fallbacks []Source, log *zap.Logger) *Manager {
	if primary == nil {
		panic("source.Manager: primary is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	names := make([]string, 0, len(fallbacks))
	for _, f := range fallbacks {
		names = append(names, f.Name())
	}
	log.Info("source manager initialized",
		zap.String("primary", primary.Name()),
		zap.Strings("fallbacks", names),
	)
	return &Manager{primary: primary, fallback: fallbacks, log: log}
}

// Name returns the primary source name. Manager is a facade, so using
// the primary keeps logs compatible with existing source-level labels.
func (m *Manager) Name() string { return m.primary.Name() }

// Primary returns the configured primary source (for /health).
func (m *Manager) Primary() Source { return m.primary }

// Fallbacks returns the configured fallback sources (read-only view).
func (m *Manager) Fallbacks() []Source { return m.fallback }

// HealthCheck pings the primary source. It lets Manager itself satisfy
// Source for call sites that want fallback-enabled Fetch* methods but
// only need a cheap liveness check against the configured primary.
func (m *Manager) HealthCheck(ctx context.Context) error { return m.primary.HealthCheck(ctx) }

// HealthReport summarizes primary + fallbacks liveness.
type HealthReport struct {
	Primary  string `json:"primary"`
	Fallback []struct {
		Name string `json:"name"`
		OK   bool   `json:"ok"`
		Err  string `json:"error,omitempty"`
	} `json:"fallback"`
}

// HealthReport pings every source and returns aggregated status.
func (m *Manager) HealthReport(ctx context.Context) HealthReport {
	r := HealthReport{Primary: m.primary.Name()}
	for _, f := range m.fallback {
		entry := struct {
			Name string `json:"name"`
			OK   bool   `json:"ok"`
			Err  string `json:"error,omitempty"`
		}{Name: f.Name()}
		if err := f.HealthCheck(ctx); err != nil {
			entry.Err = err.Error()
		} else {
			entry.OK = true
		}
		r.Fallback = append(r.Fallback, entry)
	}
	return r
}

// ---- fallback helper ----

// trySources runs op on primary, then fallbacks in order.
//
// Returns:
//   - first successful result, OR
//   - first non-transient error (for example ErrNoData), OR
//   - error wrapping the last attempted source error if all fail.
func logTransientFallback(log *zap.Logger, opName string, src Source, idx int, err error) {
	fields := []zap.Field{
		zap.String("op", opName),
		zap.String("source", src.Name()),
		zap.Error(err),
	}
	if idx >= 0 {
		fields = append(fields, zap.Int("idx", idx))
	}
	if errors.Is(err, ErrNotImplemented) {
		log.Debug("source op not supported, trying fallback", fields...)
		return
	}
	log.Warn("source op failed (transient), trying fallback", fields...)
}

func trySources[T any](
	ctx context.Context,
	opName string,
	primary Source,
	fallbacks []Source,
	log *zap.Logger,
	op func(ctx context.Context, s Source) (T, error),
) (T, error) {
	var zero T
	// G22.5.a: wrap each per-source attempt (primary + each
	// fallback) with metrics. We observe the latency of every
	// attempt, not just the one that succeeded — fallback
	// attempts that fail are still wire / parse time we
	// spent, and dashboards want to see the fallback-slow
	// scenario (e.g. tushare 401 retries for 30s before
	// tencent returns). See core/metrics/source.go header for
	// label cardinality.
	start := time.Now()
	res, err := op(ctx, primary)
	observeSourceAttempt(opName, primary.Name(), time.Since(start), err)
	if err == nil {
		return res, nil
	}
	if !IsTransient(err) {
		log.Warn("source op failed (permanent)",
			zap.String("op", opName),
			zap.String("source", primary.Name()),
			zap.Error(err),
		)
		return zero, err
	}
	logTransientFallback(log, opName, primary, -1, err)
	lastSource := primary.Name()
	lastErr := err
	for i, fb := range fallbacks {
		fbStart := time.Now()
		res, err = op(ctx, fb)
		observeSourceAttempt(opName, fb.Name(), time.Since(fbStart), err)
		if err == nil {
			log.Info("source op succeeded via fallback",
				zap.String("op", opName),
				zap.Int("idx", i),
				zap.String("source", fb.Name()),
			)
			metrics.SourceFallbackUsedTotal.WithLabelValues(opName, fb.Name()).Inc()
			return res, nil
		}
		if !IsTransient(err) {
			log.Warn("fallback failed (permanent)",
				zap.String("op", opName),
				zap.Int("idx", i),
				zap.String("source", fb.Name()),
				zap.Error(err),
			)
			return zero, err
		}
		logTransientFallback(log, opName, fb, i, err)
		lastSource = fb.Name()
		lastErr = err
	}
	// All sources tried, all failed transient. Emit one
	// "exhausted" event so dashboards can alert on "the
	// whole fallback chain is down" distinctly from "primary
	// is degraded but fallback is carrying" (which is the
	// SourceFallbackUsedTotal signal).
	metrics.SourceFetchTotal.WithLabelValues(lastSource, opName, "error_exhausted").Inc()
	metrics.SourceErrorsTotal.WithLabelValues(lastSource, opName, "exhausted").Inc()
	return zero, fmt.Errorf("source op %s exhausted all sources, last err from %s: %w",
		opName, lastSource, lastErr)
}

// classifySourceStatus maps a source error to a stable status
// label for SourceFetchTotal / SourceErrorsTotal. Keeps the
// metric cardinality bounded (5 values: ok / error_transient /
// error_permanent / error_not_implemented / error_exhausted)
// and the alert rules simple.
func classifySourceStatus(err error) string {
	if err == nil {
		return "ok"
	}
	if errors.Is(err, ErrNotImplemented) {
		return "error_not_implemented"
	}
	if IsTransient(err) {
		return "error_transient"
	}
	return "error_permanent"
}

// classifySourceKind is the same mapping as classifySourceStatus
// but drops the "ok" case (errors_total only counts errors).
func classifySourceKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, ErrNotImplemented) {
		return "not_implemented"
	}
	if IsTransient(err) {
		return "transient"
	}
	return "permanent"
}

// observeSourceAttempt is a small helper that records one
// attempt's outcome (success or error) into the source
// metrics. Hoisted out of trySources so the latency timer
// stays close to the call it measures.
func observeSourceAttempt(opName, sourceName string, dur time.Duration, err error) {
	status := classifySourceStatus(err)
	metrics.SourceFetchTotal.WithLabelValues(sourceName, opName, status).Inc()
	metrics.SourceFetchDurationSeconds.WithLabelValues(sourceName, opName).Observe(dur.Seconds())
	if err != nil {
		kind := classifySourceKind(err)
		if kind != "" {
			metrics.SourceErrorsTotal.WithLabelValues(sourceName, opName, kind).Inc()
		}
	}
}

// ---- public Fetch* methods (mirror the Source interface) ----

// FetchStockList forwards to Source.FetchStockList with fallback.
func (m *Manager) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	return trySources(ctx, "FetchStockList", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.Stock, error) {
			return s.FetchStockList(ctx)
		})
}

// FetchIndexList forwards to Source.FetchIndexList with fallback.
func (m *Manager) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	return trySources(ctx, "FetchIndexList", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.IndexBasic, error) {
			return s.FetchIndexList(ctx)
		})
}

// FetchIndustryList forwards to Source.FetchIndustryList with fallback.
func (m *Manager) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	return trySources(ctx, "FetchIndustryList", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.Industry, error) {
			return s.FetchIndustryList(ctx)
		})
}

// FetchKlineDaily forwards to Source.FetchKlineDaily with fallback.
func (m *Manager) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	return trySources(ctx, "FetchKlineDaily", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.KlineDaily, error) {
			return s.FetchKlineDaily(ctx, tsCode, start, end)
		})
}

// FetchKline30M forwards to Source.FetchKline30M with fallback.
func (m *Manager) FetchKline30M(ctx context.Context, tsCode string, tradeDate time.Time) ([]model.Kline30M, error) {
	return trySources(ctx, "FetchKline30M", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.Kline30M, error) {
			return s.FetchKline30M(ctx, tsCode, tradeDate)
		})
}

// FetchQuoteRealtime forwards to Source.FetchQuoteRealtime with fallback.
func (m *Manager) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	return trySources(ctx, "FetchQuoteRealtime", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.QuoteRealtime, error) {
			return s.FetchQuoteRealtime(ctx, tsCodes)
		})
}

// FetchFinancialBalance forwards to Source.FetchFinancialBalance with fallback.
func (m *Manager) FetchFinancialBalance(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialBalance, error) {
	return trySources(ctx, "FetchFinancialBalance", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.FinancialBalance, error) {
			return s.FetchFinancialBalance(ctx, tsCode, period)
		})
}

// FetchFinancialCashflow forwards to Source.FetchFinancialCashflow with fallback.
func (m *Manager) FetchFinancialCashflow(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialCashflow, error) {
	return trySources(ctx, "FetchFinancialCashflow", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.FinancialCashflow, error) {
			return s.FetchFinancialCashflow(ctx, tsCode, period)
		})
}

// FetchFinancialIncome forwards to Source.FetchFinancialIncome with fallback.
func (m *Manager) FetchFinancialIncome(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIncome, error) {
	return trySources(ctx, "FetchFinancialIncome", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.FinancialIncome, error) {
			return s.FetchFinancialIncome(ctx, tsCode, period)
		})
}

// FetchFinancialIndicator forwards to Source.FetchFinancialIndicator with fallback.
func (m *Manager) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	return trySources(ctx, "FetchFinancialIndicator", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.FinancialIndicator, error) {
			return s.FetchFinancialIndicator(ctx, tsCode, period)
		})
}

// FetchTopList forwards to Source.FetchTopList with fallback (G17.1).
func (m *Manager) FetchTopList(ctx context.Context, tradeDate time.Time) ([]model.TopList, error) {
	return trySources(ctx, "FetchTopList", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.TopList, error) {
			return s.FetchTopList(ctx, tradeDate)
		})
}

// FetchZtPool forwards to Source.FetchZtPool with fallback (G17.1).
func (m *Manager) FetchZtPool(ctx context.Context, tradeDate time.Time) ([]model.ZtPool, error) {
	return trySources(ctx, "FetchZtPool", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.ZtPool, error) {
			return s.FetchZtPool(ctx, tradeDate)
		})
}

// FetchDepth forwards to Source.FetchDepth with fallback (G18.1).
func (m *Manager) FetchDepth(ctx context.Context, tsCode string) ([]model.DepthSnapshot, error) {
	return trySources(ctx, "FetchDepth", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.DepthSnapshot, error) {
			return s.FetchDepth(ctx, tsCode)
		})
}

// FetchLargeOrder forwards to Source.FetchLargeOrder with fallback (G18.1).
func (m *Manager) FetchLargeOrder(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return trySources(ctx, "FetchLargeOrder", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.LargeOrder, error) {
			return s.FetchLargeOrder(ctx, tsCode, since)
		})
}

// FetchPerFill forwards to Source.FetchPerFill with fallback (G22.1).
func (m *Manager) FetchPerFill(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return trySources(ctx, "FetchPerFill", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.LargeOrder, error) {
			return s.FetchPerFill(ctx, tsCode, since)
		})
}

// FetchPerTick forwards to Source.FetchPerTick with fallback (G22.10).
// Mirrors the FetchPerFill forwarding pattern — primary first, then
// each fallback in order. tushare + tencent return ErrNotImplemented
// today; only akshare has the public realtime per-tick endpoint.
func (m *Manager) FetchPerTick(ctx context.Context, tsCode string, since time.Time) ([]model.LargeOrder, error) {
	return trySources(ctx, "FetchPerTick", m.primary, m.fallback, m.log,
		func(ctx context.Context, s Source) ([]model.LargeOrder, error) {
			return s.FetchPerTick(ctx, tsCode, since)
		})
}
