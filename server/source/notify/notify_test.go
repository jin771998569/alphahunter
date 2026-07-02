package notify_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"go.uber.org/zap"

	"alphahunter/source/notify"
)

func TestMockChannel_RecordsCalls(t *testing.T) {
	m := notify.NewMock(notify.MockConfig{})
	if err := m.Send(context.Background(), notify.Message{Title: "t", Content: "c"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	calls := m.Calls()
	if len(calls) != 1 || calls[0].Title != "t" || calls[0].Content != "c" {
		t.Fatalf("unexpected calls: %+v", calls)
	}
}

func TestMockChannel_SendErr(t *testing.T) {
	want := errors.New("simulated")
	m := notify.NewMock(notify.MockConfig{SendErr: want})
	err := m.Send(context.Background(), notify.Message{})
	if err != want {
		t.Fatalf("expected %v, got %v", want, err)
	}
}

func TestWeChat_Success(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("bad content type: %q", r.Header.Get("Content-Type"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	ch, err := notify.NewWeChat(notify.WeChatConfig{WebhookURL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if err := ch.Send(context.Background(), notify.Message{Title: "t", Content: "c"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected 1 call, got %d", calls.Load())
	}
}

func TestWeChat_NonZeroErrcode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":40001,"errmsg":"invalid token"}`))
	}))
	defer srv.Close()
	ch, _ := notify.NewWeChat(notify.WeChatConfig{WebhookURL: srv.URL})
	err := ch.Send(context.Background(), notify.Message{Title: "x"})
	if err == nil {
		t.Fatal("expected error")
	}
	if !strings.Contains(err.Error(), "40001") {
		t.Fatalf("expected errcode in error, got %v", err)
	}
}

func TestWeChat_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	ch, _ := notify.NewWeChat(notify.WeChatConfig{WebhookURL: srv.URL})
	if err := ch.Send(context.Background(), notify.Message{}); err == nil {
		t.Fatal("expected error on 403")
	}
}

func TestWeChat_RequiresURL(t *testing.T) {
	if _, err := notify.NewWeChat(notify.WeChatConfig{}); err == nil {
		t.Fatal("expected error when WebhookURL empty")
	}
}

func TestFeishu_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"StatusCode":0,"StatusMessage":"success"}`))
	}))
	defer srv.Close()
	ch, _ := notify.NewFeishu(notify.FeishuConfig{WebhookURL: srv.URL})
	if err := ch.Send(context.Background(), notify.Message{Title: "t", Content: "c"}); err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
}

func TestFeishu_NonZeroStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"StatusCode":1,"StatusMessage":"invalid"}`))
	}))
	defer srv.Close()
	ch, _ := notify.NewFeishu(notify.FeishuConfig{WebhookURL: srv.URL})
	if err := ch.Send(context.Background(), notify.Message{}); err == nil {
		t.Fatal("expected error")
	}
}

func TestFeishu_RequiresURL(t *testing.T) {
	if _, err := notify.NewFeishu(notify.FeishuConfig{}); err == nil {
		t.Fatal("expected error when WebhookURL empty")
	}
}

// ---- Manager ----

func TestManager_FansOut(t *testing.T) {
	ch1 := notify.NewMock(notify.MockConfig{Name: "a"})
	ch2 := notify.NewMock(notify.MockConfig{Name: "b"})
	mgr := notify.NewManager([]notify.Channel{ch1, ch2}, zap.NewNop())
	if err := mgr.Send(context.Background(), notify.Message{Title: "t"}); err != nil {
		t.Fatal(err)
	}
	if len(ch1.Calls()) != 1 || len(ch2.Calls()) != 1 {
		t.Fatalf("expected 1 call each, got %d/%d", len(ch1.Calls()), len(ch2.Calls()))
	}
}

func TestManager_ContinuesOnError(t *testing.T) {
	failing := notify.NewMock(notify.MockConfig{Name: "fail", SendErr: errors.New("nope")})
	ok := notify.NewMock(notify.MockConfig{Name: "ok"})
	mgr := notify.NewManager([]notify.Channel{failing, ok}, zap.NewNop())
	err := mgr.Send(context.Background(), notify.Message{Title: "t"})
	if err == nil {
		t.Fatal("expected error from failing channel")
	}
	if len(ok.Calls()) != 1 {
		t.Fatalf("expected ok channel to still receive call, got %d", len(ok.Calls()))
	}
}

func TestManager_NoChannels(t *testing.T) {
	mgr := notify.NewManager(nil, zap.NewNop())
	if err := mgr.Send(context.Background(), notify.Message{}); err != nil {
		t.Fatalf("expected no-op, got %v", err)
	}
}

func TestMockChannel_ConcurrentSafe(t *testing.T) {
	m := notify.NewMock(notify.MockConfig{})
	done := make(chan struct{})
	for i := 0; i < 10; i++ {
		go func() {
			for j := 0; j < 5; j++ {
				_ = m.Send(context.Background(), notify.Message{Title: "t"})
			}
			done <- struct{}{}
		}()
	}
	for i := 0; i < 10; i++ {
		<-done
	}
	// Allow scheduling.
	time.Sleep(10 * time.Millisecond)
	if got := len(m.Calls()); got != 50 {
		t.Fatalf("expected 50 calls, got %d", got)
	}
}