package initialize

import (
	"testing"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/global"
)

func TestInitKnowledgeService_RespectsConfigAndDependencies(t *testing.T) {
	oldDB, oldLog, oldCfg, oldSvc := global.AH_DB, global.AH_LOG, global.AH_CONFIG, global.AH_KNOWLEDGE_SVC
	t.Cleanup(func() {
		global.AH_DB, global.AH_LOG, global.AH_CONFIG, global.AH_KNOWLEDGE_SVC = oldDB, oldLog, oldCfg, oldSvc
	})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	global.AH_DB = db
	global.AH_LOG = zap.NewNop()
	global.AH_CONFIG = config.Config{Knowledge: config.Knowledge{Enabled: false}}
	global.AH_KNOWLEDGE_SVC = nil
	if got := InitKnowledgeService(); got != nil || global.AH_KNOWLEDGE_SVC != nil {
		t.Fatalf("disabled knowledge service = %v, global = %v; want nil", got, global.AH_KNOWLEDGE_SVC)
	}
	global.AH_CONFIG.Knowledge.Enabled = true
	if got := InitKnowledgeService(); got == nil || global.AH_KNOWLEDGE_SVC != got {
		t.Fatalf("enabled knowledge service = %v, global = %v; want same non-nil service", got, global.AH_KNOWLEDGE_SVC)
	}
}
