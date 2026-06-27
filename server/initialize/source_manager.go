package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
	"alphahunter/source"
	"alphahunter/source/akshare"
	"alphahunter/source/tushare"
)

// InitSourceManager wires up the data-source layer AND the read-side
// market service (Phase G4.2).
//
// Default topology (G3.1):
//
//	primary  = akshare     (handles market domain: stock list, kline, quote)
//	fallback = tushare     (handles financial domain: balance/cashflow/income/indicator)
//
// Each side implements source.Source fully, but most methods return
// ErrNotImplemented on the side that doesn't own the domain. The
// Manager's trySources walks fallbacks when IsTransient(err) is true;
// G3.1 fixes IsTransient to include ErrNotImplemented, so:
//
//	mgr.FetchStockList(ctx)        → akshare returns rows  (or its real error)
//	mgr.FetchFinancialBalance(...) → akshare returns ErrNotImplemented
//	                              → Manager falls back to tushare
//	                              → tushare returns rows
//
// Returns a Manager; the result is also stashed in global.AH_SOURCE_MGR
// for the /api/v1/system/scheduler endpoint to inspect. The same
// call also builds the MarketService (Phase G4.2) — wired here
// (rather than in main.go) so the dependency graph stays in one
// place: source_manager → market_service.
func InitSourceManager() *source.Manager {
	ak := akshare.New(akshare.DefaultClientConfig(), global.AH_LOG)
	ts := tushare.New(global.AH_CONFIG.DataSource.TushareToken, global.AH_LOG)
	mgr := source.NewManager(ak, []source.Source{ts}, global.AH_LOG)
	global.AH_SOURCE_MGR = mgr

	// Build the read-side market service on top of DB + Manager.
	// DB is initialized just before us in main.go's InitGorm →
	// InitSourceManager chain, so AH_DB is guaranteed non-nil here.
	svc := service.NewMarketService(global.AH_DB, mgr, global.AH_LOG)
	global.AH_MARKET_SVC = svc

	global.AH_LOG.Info("source manager wired",
		zap.String("primary", ak.Name()),
		zap.Strings("fallbacks", []string{ts.Name()}),
		zap.Bool("market_svc", svc != nil),
	)
	return mgr
}