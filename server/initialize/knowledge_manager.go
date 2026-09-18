package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitKnowledgeService wires the private research-material service (G23.0).
// It is intentionally disabled when the feature flag or database is absent;
// public market routes remain usable in either case.
func InitKnowledgeService() *service.KnowledgeService {
	global.AH_KNOWLEDGE_SVC = nil
	if !global.AH_CONFIG.Knowledge.Enabled {
		if global.AH_LOG != nil {
			global.AH_LOG.Info("knowledge service disabled by config", zap.String("phase", "G23.0"))
		}
		return nil
	}
	if global.AH_DB == nil {
		if global.AH_LOG != nil {
			global.AH_LOG.Warn("knowledge service disabled: db not initialized")
		}
		return nil
	}
	global.AH_KNOWLEDGE_SVC = service.NewKnowledgeService(global.AH_DB, global.AH_CONFIG.Knowledge, global.AH_LOG)
	if global.AH_LOG != nil {
		global.AH_LOG.Info("knowledge service wired", zap.String("phase", "G23.0"))
	}
	return global.AH_KNOWLEDGE_SVC
}
