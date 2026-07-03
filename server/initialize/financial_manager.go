package initialize

import (
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// InitFinancialService wires the FinancialService (Phase G5, exposed
// in G12.9 alongside the missing handlers). Depends only on db.
func InitFinancialService() *service.FinancialService {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; financial service disabled")
		return nil
	}
	svc := service.NewFinancialService(global.AH_DB)
	global.AH_FINANCIAL_SVC = svc
	global.AH_LOG.Info("financial service wired",
		zap.String("phase", "G5/G12.9"),
	)
	return svc
}

// InitIndustryService wires the IndustryService (Phase G5, exposed in
// G12.9 alongside the inverse-lookup handler). Depends only on db.
func InitIndustryService() *service.IndustryService {
	if global.AH_DB == nil {
		global.AH_LOG.Warn("db not initialized; industry service disabled")
		return nil
	}
	svc := service.NewIndustryService(global.AH_DB)
	global.AH_INDUSTRY_SVC = svc
	global.AH_LOG.Info("industry service wired",
		zap.String("phase", "G5/G12.9"),
	)
	return svc
}