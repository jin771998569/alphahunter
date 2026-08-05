package initialize

import (
	"go.uber.org/zap"

	appconfig "alphahunter/config"
	"alphahunter/global"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/akshare"
	"alphahunter/source/tencent"
	"alphahunter/source/tushare"
)

// InitSourceManager wires up the data-source layer AND the read-side
// market service (Phase G4.2).
//
// Default topology (G18):
//
//	primary  = tencent            (realtime quote + daily kline)
//	fallback = akshare, tushare   (catalog/intraday + financial)
//
// Each side implements source.Source fully, but most methods return
// ErrNotImplemented on the side that doesn't own the domain. The
// Manager's trySources walks fallbacks when IsTransient(err) is true;
// G3.1 fixes IsTransient to include ErrNotImplemented, so:
//
//	mgr.FetchQuoteRealtime(ctx)     → tencent returns rows
//	mgr.FetchStockList(ctx)         → tencent returns ErrNotImplemented
//	                               → Manager falls back to akshare
//	mgr.FetchFinancialBalance(...)  → tencent + akshare return ErrNotImplemented
//	                               → Manager falls back to tushare
//
// G22.11 refines the final "exhausted" error: a source that returned
// ErrNotImplemented is treated as a capability skip (not a real
// failure) and does NOT pollute the lastErr / lastSource. So when
// akshare (the only real implementer of FetchPerFill) fails
// transiently, the error points at akshare — not at the trailing
// tushare stub. See server/source/manager.go:trySources doc comment
// for the full three-state attempt outcome model.
//
// Returns a Manager; the result is also stashed in global.AH_SOURCE_MGR
// for the /api/v1/system/scheduler endpoint to inspect. The same
// call also builds the MarketService (Phase G4.2) — wired here
// (rather than in main.go) so the dependency graph stays in one
// place: source_manager → market_service.
func InitSourceManager() *source.Manager {
	mgr := buildSourceManager(global.AH_CONFIG, global.AH_LOG)
	global.AH_SOURCE_MGR = mgr

	// Build the read-side market service on top of DB + Manager.
	// DB is initialized just before us in main.go's InitGorm →
	// InitSourceManager chain, so AH_DB is guaranteed non-nil here.
	svc := service.NewMarketService(global.AH_DB, mgr, global.AH_LOG)
	global.AH_MARKET_SVC = svc

	global.AH_LOG.Info("source manager wired",
		zap.String("primary", mgr.Primary().Name()),
		zap.Strings("fallbacks", sourceNames(mgr.Fallbacks())),
		zap.Bool("market_svc", svc != nil),
	)
	return mgr
}

func buildSourceManager(cfg appconfig.Config, log *zap.Logger) *source.Manager {
	tx := tencent.New(tencent.DefaultClientConfig(), log)
	ak := akshare.New(akshare.DefaultClientConfig(), log)
	ts := tushare.New(cfg.DataSource.TushareToken, log)
	return source.NewManager(tx, []source.Source{ak, ts}, log)
}

func sourceNames(sources []source.Source) []string {
	names := make([]string, len(sources))
	for i, item := range sources {
		names[i] = item.Name()
	}
	return names
}
