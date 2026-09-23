package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/model"
	"alphahunter/source/llm"
)

// aiPickTestDB spins up an in-memory sqlite with the ai_pick
// table migrated. Per-test isolation via unique DSN (mirrors
// the G17.5 chip / top_list test pattern).
func aiPickTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := "file:ai_pick_" + t.Name() + "?mode=memory&cache=shared"
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AIPick{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

// newTestLLMManager builds a manager with a single mock provider
// using a fixed response, so we can assert both success and
// failure paths without a real LLM.
func newTestLLMManager(t *testing.T, fixedResp string, chatErr error) *llm.Manager {
	t.Helper()
	cfg := llm.MockConfig{
		Name:          "mock",
		EchoPrefix:    "",
		FixedResponse: fixedResp,
		ChatErr:       chatErr,
	}
	mock := llm.NewMock(cfg)
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", zap.NewNop())
	if err != nil {
		t.Fatalf("new manager: %v", err)
	}
	return mgr
}

func TestAIPickService_GeneratePick_Success(t *testing.T) {
	db := aiPickTestDB(t)
	mgr := newTestLLMManager(t, `{"action":"buy","confidence":0.75,"reason":"强势突破"}`, nil)
	svc := NewAIPickService(db, mgr, zap.NewNop())

	row, err := svc.GeneratePick(context.Background(), PickInput{
		TSCode: "600519.SH",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GeneratePick: %v", err)
	}
	if row.TSCode != "600519.SH" {
		t.Errorf("ts_code = %q, want 600519.SH", row.TSCode)
	}
	if row.Action != model.AIPickActionBuy {
		t.Errorf("action = %q, want buy", row.Action)
	}
	want, _ := decimal.NewFromString("0.7500")
	if !row.Confidence.Equal(want) {
		t.Errorf("confidence = %s, want 0.7500", row.Confidence.String())
	}
	if row.Reason != "强势突破" {
		t.Errorf("reason = %q, want 强势突破", row.Reason)
	}
	if row.ProviderName != "mock" {
		t.Errorf("provider = %q, want mock", row.ProviderName)
	}
}

func TestBuildPickPrompt_ContextIncludesBoundedEvidence(t *testing.T) {
	in := PickInput{
		TSCode: "000001.SZ",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
		Context: &PickContext{
			Industry:     IndustryReview{Stage: "加速", Score: 82, Drivers: []string{"资金流入", "盈利改善"}, Risks: []string{"拥挤度上升"}},
			FactorScores: map[string]float64{"trend": 78, "capital": 65},
			Evidence:     []PickEvidence{{Kind: "news", Text: "行业订单增长", AsOf: "2026-07-21"}, {Kind: "kline", Text: "20日相对强度领先", AsOf: "2026-07-22"}},
		},
	}
	prompt := buildPickPrompt(in)
	for _, want := range []string{"加速", "82", "资金流入", "拥挤度上升", "trend", "行业订单增长", "2026-07-22"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("prompt missing %q: %s", want, prompt)
		}
	}
	if strings.Contains(prompt, "未提供的财务事实") {
		t.Fatal("prompt invented evidence")
	}
}

func TestBuildPickPrompt_EmptyContextKeepsCompatibility(t *testing.T) {
	prompt := buildPickPrompt(PickInput{TSCode: "600519.SH", AsOf: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)})
	if prompt != "Stock code: 600519.SH\nTrade date: 2026-07-22" {
		t.Fatalf("prompt=%q, want legacy two-line prompt", prompt)
	}
}

func TestAIPickService_GeneratePick_CodeFenceTolerated(t *testing.T) {
	db := aiPickTestDB(t)
	// Some cheap OpenAI clones wrap JSON in ```json ... ``` even
	// when JSONMode is set. parsePickResponse must strip that.
	mgr := newTestLLMManager(t, "```json\n{\"action\":\"hold\",\"confidence\":0.5,\"reason\":\"震荡\"}\n```", nil)
	svc := NewAIPickService(db, mgr, zap.NewNop())

	row, err := svc.GeneratePick(context.Background(), PickInput{
		TSCode: "000001.SZ",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GeneratePick: %v", err)
	}
	if row.Action != model.AIPickActionHold {
		t.Errorf("action = %q, want hold", row.Action)
	}
	if row.Reason != "震荡" {
		t.Errorf("reason = %q, want 震荡", row.Reason)
	}
}

func TestAIPickService_GeneratePick_BadJSONPersistsRawWithActionUnknown(t *testing.T) {
	db := aiPickTestDB(t)
	mgr := newTestLLMManager(t, "this is not json at all", nil)
	svc := NewAIPickService(db, mgr, zap.NewNop())

	row, err := svc.GeneratePick(context.Background(), PickInput{
		TSCode: "601318.SH",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("GeneratePick should not error on bad JSON: %v", err)
	}
	// Bad JSON → action = "unknown", confidence = 0, raw persisted.
	if row.Action != "unknown" {
		t.Errorf("action = %q, want unknown", row.Action)
	}
	if !row.Confidence.IsZero() {
		t.Errorf("confidence = %s, want 0", row.Confidence.String())
	}
	if row.RawResponse != "this is not json at all" {
		t.Errorf("raw_response not persisted: %q", row.RawResponse)
	}
}

func TestAIPickService_GeneratePick_NilLLMErrors(t *testing.T) {
	db := aiPickTestDB(t)
	svc := NewAIPickService(db, nil, zap.NewNop())
	_, err := svc.GeneratePick(context.Background(), PickInput{
		TSCode: "600519.SH",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
	})
	if err == nil {
		t.Fatal("expected error for nil llm manager, got nil")
	}
}

func TestAIPickService_GeneratePick_EmptyTSCodeErrors(t *testing.T) {
	db := aiPickTestDB(t)
	mgr := newTestLLMManager(t, `{"action":"buy","confidence":0.5,"reason":"x"}`, nil)
	svc := NewAIPickService(db, mgr, zap.NewNop())
	_, err := svc.GeneratePick(context.Background(), PickInput{
		TSCode: "",
		AsOf:   time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
	})
	if err == nil {
		t.Fatal("expected error for empty tsCode, got nil")
	}
}

func TestAIPickService_GetLatestByCode(t *testing.T) {
	db := aiPickTestDB(t)
	svc := NewAIPickService(db, nil, zap.NewNop())

	// Seed two picks for the same code, the second newer.
	old := model.AIPick{
		TSCode:   "600519.SH",
		PickDate: time.Date(2026, 7, 21, 0, 0, 0, 0, time.UTC),
		Action:   model.AIPickActionHold,
		PickTime: time.Date(2026, 7, 21, 10, 0, 0, 0, time.UTC),
	}
	newer := model.AIPick{
		TSCode:   "600519.SH",
		PickDate: time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC),
		Action:   model.AIPickActionBuy,
		PickTime: time.Date(2026, 7, 22, 10, 0, 0, 0, time.UTC),
	}
	if err := db.Create(&old).Error; err != nil {
		t.Fatalf("seed old: %v", err)
	}
	if err := db.Create(&newer).Error; err != nil {
		t.Fatalf("seed newer: %v", err)
	}

	got, err := svc.GetLatestByCode(context.Background(), "600519.SH")
	if err != nil {
		t.Fatalf("GetLatestByCode: %v", err)
	}
	if got.Action != model.AIPickActionBuy {
		t.Errorf("action = %q, want buy (the newer pick)", got.Action)
	}
}

func TestAIPickService_GetLatestByCode_NotFound(t *testing.T) {
	db := aiPickTestDB(t)
	svc := NewAIPickService(db, nil, zap.NewNop())
	_, err := svc.GetLatestByCode(context.Background(), "999999.SH")
	if err != ErrNotFound {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
}

func TestAIPickService_GetByCode_ClampsDays(t *testing.T) {
	db := aiPickTestDB(t)
	svc := NewAIPickService(db, nil, zap.NewNop())

	// Seed 3 picks at -3d, -30d, -100d from time.Now(). The
	// service computes cutoff = time.Now() - days, so we must
	// seed with the same wall clock reference (no fixed
	// `time.Date(...)`) and leave at least a 1-day margin on
	// either side of the cutoff boundary — otherwise the
	// sub-second skew between seed-time and query-time can
	// drop a row that was nominally equal to the cutoff
	// (SQLite stores datetime as text and compares lexicographically).
	now := time.Now()
	for _, d := range []int{3, 30, 100} {
		row := model.AIPick{
			TSCode:   "600519.SH",
			PickDate: now.AddDate(0, 0, -d),
			Action:   model.AIPickActionBuy,
			PickTime: now.AddDate(0, 0, -d),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed -%dd: %v", d, err)
		}
	}

	got10, err := svc.GetByCode(context.Background(), "600519.SH", 10)
	if err != nil {
		t.Fatalf("GetByCode(10): %v", err)
	}
	if len(got10) != 1 {
		t.Errorf("days=10 returned %d rows, want 1 (only -3d within 10d window)", len(got10))
	}

	got60, err := svc.GetByCode(context.Background(), "600519.SH", 60)
	if err != nil {
		t.Fatalf("GetByCode(60): %v", err)
	}
	if len(got60) != 2 {
		t.Errorf("days=60 returned %d rows, want 2 (-3d + -30d within 60d)", len(got60))
	}

	got999, err := svc.GetByCode(context.Background(), "600519.SH", 999)
	if err != nil {
		t.Fatalf("GetByCode(999): %v", err)
	}
	if len(got999) != 3 {
		t.Errorf("days=999 (clamped to 365) returned %d rows, want 3", len(got999))
	}
}

func TestAIPickService_GetByDate(t *testing.T) {
	db := aiPickTestDB(t)
	svc := NewAIPickService(db, nil, zap.NewNop())

	asOf := time.Date(2026, 7, 22, 0, 0, 0, 0, time.UTC)
	for _, code := range []string{"600519.SH", "000001.SZ", "601318.SH"} {
		row := model.AIPick{
			TSCode:   code,
			PickDate: asOf,
			Action:   model.AIPickActionBuy,
			PickTime: time.Now(),
		}
		if err := db.Create(&row).Error; err != nil {
			t.Fatalf("seed %s: %v", code, err)
		}
	}
	// One row for a different date — must NOT appear.
	other := model.AIPick{
		TSCode:   "999999.SH",
		PickDate: asOf.AddDate(0, 0, -1),
		Action:   model.AIPickActionBuy,
		PickTime: time.Now(),
	}
	if err := db.Create(&other).Error; err != nil {
		t.Fatalf("seed other: %v", err)
	}

	got, err := svc.GetByDate(context.Background(), asOf)
	if err != nil {
		t.Fatalf("GetByDate: %v", err)
	}
	if len(got) != 3 {
		t.Errorf("returned %d rows, want 3 (only the asOf date)", len(got))
	}
}

func TestParsePickResponse_Variants(t *testing.T) {
	cases := []struct {
		name    string
		in      string
		want    llmPickResponse
		wantErr bool
	}{
		{
			name: "clean JSON",
			in:   `{"action":"buy","confidence":0.8,"reason":"test"}`,
			want: llmPickResponse{Action: "buy", Confidence: 0.8, Reason: "test"},
		},
		{
			name: "with markdown fence",
			in:   "```json\n{\"action\":\"sell\",\"confidence\":0.6,\"reason\":\"overvalued\"}\n```",
			want: llmPickResponse{Action: "sell", Confidence: 0.6, Reason: "overvalued"},
		},
		{
			name: "leading/trailing whitespace",
			in:   "  \n  {\"action\":\"hold\",\"confidence\":0.5,\"reason\":\"wait\"}  \n",
			want: llmPickResponse{Action: "hold", Confidence: 0.5, Reason: "wait"},
		},
		{
			name:    "empty",
			in:      "",
			wantErr: true,
		},
		{
			name:    "not JSON",
			in:      "hello world",
			wantErr: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parsePickResponse(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got nil (got %+v)", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.Action != tc.want.Action {
				t.Errorf("action = %q, want %q", got.Action, tc.want.Action)
			}
			if got.Confidence != tc.want.Confidence {
				t.Errorf("confidence = %f, want %f", got.Confidence, tc.want.Confidence)
			}
			if got.Reason != tc.want.Reason {
				t.Errorf("reason = %q, want %q", got.Reason, tc.want.Reason)
			}
		})
	}
}
