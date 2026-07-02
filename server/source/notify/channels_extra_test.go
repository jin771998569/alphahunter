package notify_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"alphahunter/source/notify"
)

// ---- Telegram ----

func TestTelegram_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.Path, "/botTEST-TOKEN/sendMessage") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer srv.Close()
	ch, err := notify.NewTelegram(notify.TelegramConfig{
		Name: "t", BotToken: "TEST-TOKEN", ChatID: "12345", APIBase: srv.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(context.Background(), notify.Message{Title: "t", Content: "c"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestTelegram_NotOK(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"description":"chat not found"}`))
	}))
	defer srv.Close()
	ch, _ := notify.NewTelegram(notify.TelegramConfig{BotToken: "x", ChatID: "y", APIBase: srv.URL})
	err := ch.Send(context.Background(), notify.Message{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "chat not found") {
		t.Fatalf("expected err about chat not found, got %v", err)
	}
}

func TestTelegram_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	ch, _ := notify.NewTelegram(notify.TelegramConfig{BotToken: "x", ChatID: "y", APIBase: srv.URL})
	if err := ch.Send(context.Background(), notify.Message{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestTelegram_RequiresFields(t *testing.T) {
	if _, err := notify.NewTelegram(notify.TelegramConfig{}); err == nil {
		t.Fatal("expected error when BotToken empty")
	}
	if _, err := notify.NewTelegram(notify.TelegramConfig{BotToken: "x"}); err == nil {
		t.Fatal("expected error when ChatID empty")
	}
}

// ---- Discord ----

func TestDiscord_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent) // Discord typically returns 204
	}))
	defer srv.Close()
	ch, err := notify.NewDiscord(notify.DiscordConfig{WebhookURL: srv.URL, Name: "d"})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(context.Background(), notify.Message{Title: "t", Content: "c"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestDiscord_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "invalid webhook", http.StatusBadRequest)
	}))
	defer srv.Close()
	ch, _ := notify.NewDiscord(notify.DiscordConfig{WebhookURL: srv.URL})
	if err := ch.Send(context.Background(), notify.Message{}); err == nil {
		t.Fatal("expected error on 400")
	}
}

func TestDiscord_RequiresURL(t *testing.T) {
	if _, err := notify.NewDiscord(notify.DiscordConfig{}); err == nil {
		t.Fatal("expected error when URL empty")
	}
}

// ---- Slack ----

func TestSlack_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()
	ch, _ := notify.NewSlack(notify.SlackConfig{WebhookURL: srv.URL, Channel: "#trades"})
	if err := ch.Send(context.Background(), notify.Message{Title: "t"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestSlack_NonOKBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"ok":false,"error":"channel_not_found"}`))
	}))
	defer srv.Close()
	ch, _ := notify.NewSlack(notify.SlackConfig{WebhookURL: srv.URL})
	err := ch.Send(context.Background(), notify.Message{})
	if err == nil {
		t.Fatal("expected error on non-ok body")
	}
}

func TestSlack_RequiresURL(t *testing.T) {
	if _, err := notify.NewSlack(notify.SlackConfig{}); err == nil {
		t.Fatal("expected error when URL empty")
	}
}

// ---- Email ----

func TestEmail_RequiresAllFields(t *testing.T) {
	cases := []notify.EmailConfig{
		{},                                                // empty
		{Host: "smtp.gmail.com"},                          // missing port/auth/from/to
		{Host: "smtp.gmail.com", Port: 587},               // missing auth/from/to
		{Host: "smtp.gmail.com", Port: 587, User: "u"},    // missing pwd/from/to
		{Host: "smtp.gmail.com", Port: 587, User: "u", Password: "p"}, // missing from/to
		{Host: "smtp.gmail.com", Port: 587, User: "u", Password: "p", From: "x"}, // missing to
	}
	for i, c := range cases {
		if _, err := notify.NewEmail(c); err == nil {
			t.Errorf("case %d: expected error", i)
		}
	}
}

func TestEmail_DefaultsApplied(t *testing.T) {
	ch, err := notify.NewEmail(notify.EmailConfig{
		Host: "smtp.example.com", Port: 587,
		User: "u", Password: "p",
		From: "bot@example.com", To: "me@example.com",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Name() != "email" {
		t.Errorf("expected default name=email, got %q", ch.Name())
	}
}

// SMTP Send tests require a real or fake SMTP server. We skip these
// in CI — EmailChannel is exercised manually when an owner wires a
// real provider. (The Send path uses stdlib net/smtp and is small.)
var _ = time.Second // keep import used