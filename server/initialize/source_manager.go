package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/source"
	"alphahunter/source/akshare"
	"alphahunter/source/tushare"
)

// InitSourceManager wires up the data-source layer.
//
// Default topology (G3.1):
//   primary  = akshare     (handles market domain: stock list, kline, quote)
//   fallback = tushare     (handles financial domain: balance/cashflow/income/indicator)
//
// Each side implements source.Source fully, but most methods return
// ErrNotImplemented on the side that doesn't own the domain. The
// Manager's trySources walks fallbacks when IsTransient(err) is true;
// G3.1 fixes IsTransient to include ErrNotImplemented, so:
//
//   mgr.FetchStockList(ctx)        → akshare returns rows  (or its real error)
//   mgr.FetchFinancialBalance(...) → akshare returns ErrNotImplemented
//                                  → Manager falls back to tushare
//                                  → tushare returns rows
//
// Returns a Manager; the result is also stashed in global.AH_SOURCE_MGR
// for the /api/v1/system/scheduler endpoint to inspect.
func InitSourceManager() *source.Manager {
	ak := akshare.New(akshare.DefaultClientConfig(), global.AH_LOG)
	ts := tushare.New(global.AH_CONFIG.DataSource.TushareToken, global.AH_LOG)
	mgr := source.NewManager(ak, []source.Source{ts}, global.AH_LOG)
	global.AH_SOURCE_MGR = mgr
	global.AH_LOG.Info("source manager wired",
		zap.String("primary", ak.Name()),
		zap.Strings("fallbacks", []string{ts.Name()}),
	)
	return mgr
}