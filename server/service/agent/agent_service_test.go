package agent_test

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/model"
	"alphahunter/service"
	"alphahunter/service/agent"
	"alphahunter/source/llm"
)

// newTestDB returns an in-memory SQLite with agent_conversations migrated.
func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", t.Name())
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.AgentConversation{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func newSvc(t *testing.T, mock *llm.MockProvider) (*agent.Service, *gorm.DB) {
	db := newTestDB(t)
	mgr, err := llm.NewManagerFromProviders([]llm.Provider{mock}, "mock", nil)
	if err != nil {
		t.Fatalf("mgr: %v", err)
	}
	return agent.NewService(db, mgr, nil, nil), db
}

// ---- Strategy registry ----

func TestStrategyByName(t *testing.T) {
	s, ok := agent.StrategyByName("ma_cross")
	if !ok || s.Name != "ma_cross" {
		t.Fatalf("expected ma_cross, got %+v ok=%v", s, ok)
	}
	if _, ok := agent.StrategyByName("nope"); ok {
		t.Fatal("expected unknown strategy to return ok=false")
	}
}

func TestNames(t *testing.T) {
	names := agent.Names()
	if len(names) != 6 {
		t.Fatalf("expected 6 strategies, got %d (%v)", len(names), names)
	}
	for _, want := range []string{"ma_cross", "chan", "elliott_wave", "trend_following", "event_driven", "growth_quality"} {
		found := false
		for _, n := range names {
			if n == want {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("missing strategy %q", want)
		}
	}
}

// ---- Chat happy path ----

func TestChat_NewConversation(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{
		FixedResponse: "MA5 上穿 MA10，形成金叉，建议关注。",
	})
	svc, db := newSvc(t, mock)

	resp, err := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross",
		TSCode:   "600519.SH",
		Message:  "现在均线什么状态？",
	})
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if resp.ConversationID == 0 {
		t.Fatal("expected non-zero ConversationID for new conversation")
	}
	if resp.Reply == "" {
		t.Fatal("expected non-empty reply")
	}
	// Verify row persisted
	var got model.AgentConversation
	if err := db.First(&got, resp.ConversationID).Error; err != nil {
		t.Fatalf("conv not persisted: %v", err)
	}
	if got.Strategy != "ma_cross" || got.TSCode != "600519.SH" {
		t.Fatalf("unexpected fields: %+v", got)
	}
}

func TestChat_ContinueConversation(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: "ok"})
	svc, _ := newSvc(t, mock)
	first, err := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross", TSCode: "x", Message: "first",
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross", TSCode: "x", Message: "second",
		ConversationID: first.ConversationID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if second.ConversationID != first.ConversationID {
		t.Fatalf("expected same conversation, got %d vs %d",
			second.ConversationID, first.ConversationID)
	}
}

func TestChat_ValidationErrors(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{})
	svc, _ := newSvc(t, mock)
	cases := []agent.ChatRequest{
		{Strategy: "", TSCode: "x", Message: "m"},
		{Strategy: "ma_cross", TSCode: "", Message: "m"},
		{Strategy: "ma_cross", TSCode: "x", Message: ""},
		{Strategy: "ma_cross", TSCode: "x", Message: "  "},
		{Strategy: "unknown", TSCode: "x", Message: "m"},
	}
	for i, req := range cases {
		_, err := svc.Chat(context.Background(), req)
		if err == nil {
			t.Errorf("case %d: expected validation err, got nil", i)
			continue
		}
		if !errors.Is(err, service.ErrBadRequest) {
			t.Errorf("case %d: expected ErrBadRequest, got %v", i, err)
		}
	}
}

func TestChat_ConversationNotFound(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{})
	svc, _ := newSvc(t, mock)
	_, err := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross", TSCode: "x", Message: "m",
		ConversationID: 9999,
	})
	if err == nil {
		t.Fatal("expected not-found")
	}
	if !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// ---- GetByID / List ----

func TestGetByID_NotFound(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{})
	svc, _ := newSvc(t, mock)
	_, err := svc.GetByID(context.Background(), 9999)
	if err == nil {
		t.Fatal("expected not-found")
	}
	if !errors.Is(err, service.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestGetByID_Found(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: "ok"})
	svc, _ := newSvc(t, mock)
	created, _ := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross", TSCode: "x", Message: "hi",
	})
	got, err := svc.GetByID(context.Background(), created.ConversationID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Strategy != "ma_cross" {
		t.Errorf("expected ma_cross, got %s", got.Strategy)
	}
}

func TestListConversations_FilterByTSCode(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{FixedResponse: "ok"})
	svc, _ := newSvc(t, mock)
	for i := 0; i < 3; i++ {
		_, _ = svc.Chat(context.Background(), agent.ChatRequest{Strategy: "ma_cross", TSCode: "A", Message: "x"})
	}
	for i := 0; i < 2; i++ {
		_, _ = svc.Chat(context.Background(), agent.ChatRequest{Strategy: "ma_cross", TSCode: "B", Message: "x"})
	}
	rows, err := svc.ListConversations(context.Background(), "A", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 {
		t.Fatalf("expected 3 rows for A, got %d", len(rows))
	}
	for _, r := range rows {
		if r.TSCode != "A" {
			t.Fatalf("expected ts_code=A, got %s", r.TSCode)
		}
	}
}

// ---- LLM error propagation ----

func TestChat_LLMErrorReturnsErr(t *testing.T) {
	mock := llm.NewMock(llm.MockConfig{ChatErr: llm.Wrap("mock", llm.ErrProviderUnavailable)})
	svc, _ := newSvc(t, mock)
	_, err := svc.Chat(context.Background(), agent.ChatRequest{
		Strategy: "ma_cross", TSCode: "x", Message: "m",
	})
	if err == nil {
		t.Fatal("expected error when LLM fails")
	}
}