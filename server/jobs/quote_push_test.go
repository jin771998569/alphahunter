package jobs

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/spf13/viper"

	"alphahunter/core/wshub"
	"alphahunter/model"
	"alphahunter/source"
)

func TestCommittedConfigUsesTradingHoursOnly(t *testing.T) {
	v := viper.New()
	v.SetConfigFile("config.yaml")
	if err := v.ReadInConfig(); err != nil {
		t.Fatal(err)
	}
	if !v.GetBool("ws.trading_hours_only") {
		t.Fatal("ws.trading_hours_only must default to true")
	}
}

type quotePushTestSource struct {
	mu        sync.Mutex
	codesSeen []string
}

func (s *quotePushTestSource) Name() string                      { return "quote-push-test" }
func (s *quotePushTestSource) HealthCheck(context.Context) error { return nil }
func (s *quotePushTestSource) FetchStockList(context.Context) ([]model.Stock, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchIndexList(context.Context) ([]model.IndexBasic, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchIndustryList(context.Context) ([]model.Industry, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchKlineDaily(context.Context, string, time.Time, time.Time) ([]model.KlineDaily, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchKline30M(context.Context, string, time.Time) ([]model.Kline30M, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchQuoteRealtime(_ context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	s.mu.Lock()
	s.codesSeen = append([]string(nil), tsCodes...)
	s.mu.Unlock()
	out := make([]model.QuoteRealtime, 0, len(tsCodes))
	for _, code := range tsCodes {
		out = append(out, model.QuoteRealtime{TSCode: code, SnapshotTime: time.Now()})
	}
	return out, nil
}
func (s *quotePushTestSource) FetchFinancialBalance(context.Context, string, time.Time) ([]model.FinancialBalance, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchFinancialCashflow(context.Context, string, time.Time) ([]model.FinancialCashflow, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchFinancialIncome(context.Context, string, time.Time) ([]model.FinancialIncome, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchFinancialIndicator(context.Context, string, time.Time) ([]model.FinancialIndicator, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchTopList(context.Context, time.Time) ([]model.TopList, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchZtPool(context.Context, time.Time) ([]model.ZtPool, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchDepth(context.Context, string) ([]model.DepthSnapshot, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchLargeOrder(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchPerFill(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}
func (s *quotePushTestSource) FetchPerTick(context.Context, string, time.Time) ([]model.LargeOrder, error) {
	return nil, source.ErrNotImplemented
}

func TestInAshareTradingHours(t *testing.T) {
	cases := []struct {
		name string
		when string
		want bool
	}{
		{name: "morning open", when: "2026-07-07T09:30:00+08:00", want: true},
		{name: "lunch break", when: "2026-07-07T12:00:00+08:00", want: false},
		{name: "afternoon", when: "2026-07-07T14:59:00+08:00", want: true},
		{name: "after close", when: "2026-07-07T15:00:00+08:00", want: false},
		{name: "weekend", when: "2026-07-11T10:00:00+08:00", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			when, err := time.Parse(time.RFC3339, tc.when)
			if err != nil {
				t.Fatalf("parse time: %v", err)
			}
			if got := InAshareTradingHours(when); got != tc.want {
				t.Fatalf("InAshareTradingHours(%s)=%v, want %v", tc.when, got, tc.want)
			}
		})
	}
}

func TestQuotePushTickBroadcastsSubscribedCodes(t *testing.T) {
	hubCtx, stopHub := context.WithCancel(context.Background())
	defer stopHub()

	hub := wshub.NewHub(nil, wshub.NewInMemoryBus(), "ws.test")
	go hub.Run(hubCtx)
	defer hub.Stop()

	client := wshub.NewClient(hub, nil)
	hub.Register(client)
	hub.Subscribe(client, []string{"600519.SH", "000001.SZ"})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := hub.Stats()
		if st.Clients == 1 && st.Codes == 2 {
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	if st := hub.Stats(); st.Clients != 1 || st.Codes != 2 {
		t.Fatalf("hub did not register subscription: %+v", st)
	}

	src := &quotePushTestSource{}
	tickCtx, cancelTick := context.WithCancel(context.Background())
	defer cancelTick()
	go func() {
		_ = QuotePushTick(tickCtx, hub, src, QuotePushConfig{
			Interval:     5 * time.Millisecond,
			FetchTimeout: 100 * time.Millisecond,
		})
	}()

	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		st := hub.Stats()
		if st.QuotesPushed >= 2 {
			src.mu.Lock()
			codesSeen := append([]string(nil), src.codesSeen...)
			src.mu.Unlock()
			if len(codesSeen) != 2 || codesSeen[0] != "000001.SZ" || codesSeen[1] != "600519.SH" {
				t.Fatalf("codes should be sorted before fetch, got %#v", codesSeen)
			}
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("quote push did not fan out snapshots: %+v", hub.Stats())
}
