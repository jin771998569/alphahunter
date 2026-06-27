package model_test

import (
	"os"
	"testing"

	"alphahunter/global"
	"alphahunter/initialize"
	"alphahunter/model"
)

// TestMain wires up config + logger + gorm once for all model tests in
// this package. Working directory must be server/ so Viper finds
// config.yaml; tests run from server/model/ by default, so we chdir
// up one level here.
//
// Skip the entire suite gracefully if the DB env isn't reachable so
// `go test ./...` works in CI without MySQL.
func TestMain(m *testing.M) {
	if err := os.Chdir(".."); err != nil {
		// Fall back: try again from cwd, Viper will error if config missing.
		_ = err
	}
	initialize.InitConfig()
	initialize.InitLogger()
	initialize.InitGorm()
	os.Exit(m.Run())
}

// TestModelSmoke verifies GORM can talk to each table by issuing a
// trivial count(*) on it. The tables exist (created by alembic) but
// are empty — count == 0 is success.
func TestModelSmoke(t *testing.T) {
	if global.AH_DB == nil {
		t.Skip("AH_DB not initialized; check MySQL connectivity")
	}

	cases := []struct {
		name string
		m    interface{}
	}{
		// market domain
		{"stock", &model.Stock{}},
		{"index_basic", &model.IndexBasic{}},
		{"industry", &model.Industry{}},
		{"kline_daily", &model.KlineDaily{}},
		{"kline_30m", &model.Kline30M{}},
		{"quote_realtime", &model.QuoteRealtime{}},
		// financial domain
		{"financial_balance", &model.FinancialBalance{}},
		{"financial_cashflow", &model.FinancialCashflow{}},
		{"financial_income", &model.FinancialIncome{}},
		{"financial_indicator", &model.FinancialIndicator{}},
		// forecast domain
		{"prediction", &model.Prediction{}},
		{"model_training", &model.ModelTraining{}},
		{"industry_snapshot", &model.IndustrySnapshot{}},
		// user domain
		{"user", &model.User{}},
		{"watchlist", &model.Watchlist{}},
		{"portfolio", &model.Portfolio{}},
		{"position", &model.Position{}},
		{"job_log", &model.JobLog{}},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var count int64
			if err := global.AH_DB.Model(c.m).Count(&count).Error; err != nil {
				t.Fatalf("count(%s) failed: %v", c.name, err)
			}
			if count < 0 {
				t.Fatalf("count(%s) = %d, expected >= 0", c.name, count)
			}
			t.Logf("%s count = %d", c.name, count)
		})
	}
}