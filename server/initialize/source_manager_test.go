package initialize

import (
	"reflect"
	"testing"

	"go.uber.org/zap"

	appconfig "alphahunter/config"
)

func TestBuildSourceManagerTopology(t *testing.T) {
	mgr := buildSourceManager(appconfig.Config{}, zap.NewNop())
	if got := mgr.Primary().Name(); got != "tencent" {
		t.Fatalf("primary=%q, want tencent", got)
	}

	fallbacks := mgr.Fallbacks()
	got := make([]string, len(fallbacks))
	for i, fallback := range fallbacks {
		got[i] = fallback.Name()
	}
	want := []string{"akshare", "tushare"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("fallbacks=%v, want %v", got, want)
	}
}
