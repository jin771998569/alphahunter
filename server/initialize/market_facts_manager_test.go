package initialize

import (
	"testing"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/global"
)

func TestInitMarketFactsService_RespectsConfigAndDependencies(t *testing.T) {
	oldDB, oldLog, oldCfg, oldSvc := global.AH_DB, global.AH_LOG, global.AH_CONFIG, global.AH_MARKET_FACTS_SVC
	t.Cleanup(func() {
		global.AH_DB, global.AH_LOG, global.AH_CONFIG, global.AH_MARKET_FACTS_SVC = oldDB, oldLog, oldCfg, oldSvc
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	global.AH_DB = db
	global.AH_LOG = zap.NewNop()
	global.AH_CONFIG = config.Config{Facts: config.Facts{Enabled: false}}
	global.AH_MARKET_FACTS_SVC = nil
	if got := InitMarketFactsService(); got != nil || global.AH_MARKET_FACTS_SVC != nil {
		t.Fatalf("disabled facts service = %v, global = %v; want nil", got, global.AH_MARKET_FACTS_SVC)
	}
	global.AH_CONFIG.Facts.Enabled = true
	if got := InitMarketFactsService(); got == nil || global.AH_MARKET_FACTS_SVC != got {
		t.Fatalf("enabled facts service = %v, global = %v; want same non-nil service", got, global.AH_MARKET_FACTS_SVC)
	}
	global.AH_DB = nil
	if got := InitMarketFactsService(); got != nil || global.AH_MARKET_FACTS_SVC != nil {
		t.Fatalf("facts service without db = %v, global = %v; want nil", got, global.AH_MARKET_FACTS_SVC)
	}
}
