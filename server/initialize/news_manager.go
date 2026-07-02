package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
	"alphahunter/source/news"
)

// InitNews wires the news aggregator (Phase G10.6). Currently registers
// one provider: eastmoney (real HTTP). Future providers (sina / weibo
// / etc.) just append to the slice.
//
// Returns nil if news.enabled=false in config (Phase G10.6 ships
// default-enabled for now).
//
// Order: independent of DB / LLM. Called after InitSourceManager so
// the aggregator is ready when AnalysisService starts using it.
func InitNews() *service.NewsAggregator {
	if !global.AH_CONFIG.News.Enabled {
		global.AH_LOG.Info("news aggregator disabled (config.news.enabled=false)")
		return nil
	}
	providers := []news.Provider{
		news.NewEastMoney(news.EastMoneyConfig{}),
	}
	agg := service.NewAggregator(providers, global.AH_LOG)
	global.AH_NEWS_AGG = agg
	global.AH_LOG.Info("news aggregator wired", zap.Int("providers", len(providers)))
	return agg
}