package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitBacktestService wires the BacktestService (Phase G12.3).
// Depends on db + MarketService (for kline fetch).
func InitBacktestService() *service.BacktestService {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; backtest service disabled")
		return nil
	}
	if global.AH_MARKET_SVC == nil {
		global.AH_LOG.Warn("market service not initialized; backtest service disabled")
		return nil
	}
	svc := service.NewBacktestService(
		global.AH_DB,
		global.AH_MARKET_SVC,
		global.AH_LOG,
	)
	global.AH_BACKTEST_SVC = svc
	global.AH_LOG.Info("backtest service wired",
		zap.String("phase", "G12.3"),
	)
	return svc
}