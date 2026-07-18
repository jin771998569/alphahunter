package jobs_test

import (
	"testing"

	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/jobs"
	"alphahunter/source"
)

func TestResolveJobFunc_FinancialSync(t *testing.T) {
	mgr := source.NewManager(&financialMockSource{}, nil, zap.NewNop())
	db := newTestDB(t)
	previousToken := global.AH_CONFIG.DataSource.TushareToken
	global.AH_CONFIG.DataSource.TushareToken = "configured-for-test"
	t.Cleanup(func() {
		global.AH_CONFIG.DataSource.TushareToken = previousToken
	})

	if !jobs.KnownJobName("financial_sync") {
		t.Fatal("financial_sync must be a known job")
	}
	fn, ok := jobs.ResolveJobFunc("financial_sync", jobs.DispatchDeps{
		Mgr: mgr,
		DB:  db,
	}, nil, 0)
	if !ok || fn == nil {
		t.Fatal("financial_sync did not resolve")
	}
}
