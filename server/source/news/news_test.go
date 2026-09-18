package news

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestMock_FetchWithLimit(t *testing.T) {
	now := time.Now()
	p := NewMock(MockConfig{
		Name: "mock",
		FixedItems: []News{
			{Title: "a", PubTime: now},
			{Title: "b", PubTime: now.Add(-time.Minute)},
			{Title: "c", PubTime: now.Add(-2 * time.Minute)},
		},
	})
	got, err := p.Fetch(context.Background(), "x", time.Time{}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 {
		t.Fatalf("expected 2, got %d", len(got))
	}
}

func TestMock_FetchWithSince(t *testing.T) {
	now := time.Now()
	p := NewMock(MockConfig{
		Name: "mock",
		FixedItems: []News{
			{Title: "old", PubTime: now.Add(-72 * time.Hour)},
			{Title: "new", PubTime: now.Add(-time.Hour)},
		},
	})
	got, _ := p.Fetch(context.Background(), "x", now.Add(-24*time.Hour), 10)
	if len(got) != 1 || got[0].Title != "new" {
		t.Fatalf("expected only 'new', got %+v", got)
	}
}

func TestEastMoney_Success(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/search/jsonp") {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		// Return JSONP wrapping a realistic eastmoney response.
		// G24.5: 字段名/时间格式以真实上游为准（date = 北京时间
		// "2006-01-02 15:04:05"，不是 showTime，也不是 RFC3339）。
		w.Header().Set("Content-Type", "application/javascript")
		body := `jQuery({"result":{"cmsArticleWebOld":[
			{"title":"600519 业绩超预期","url":"https://example.com/1","content":"茅台前三季度净利润同比+18%","date":"2026-07-02 10:00:00"},
			{"title":"600519 机构调研","url":"https://example.com/2","content":"多家基金调研","date":"2026-07-01 09:00:00"}
		]}})`
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	p := NewEastMoney(EastMoneyConfig{
		Name:       "test",
		SearchHost: srv.URL,
		SearchPath: "/search/jsonp",
		Timeout:    5 * time.Second,
	})
	items, err := p.Fetch(context.Background(), "600519", time.Time{}, 10)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	if items[0].Source != "test" {
		t.Errorf("expected source=test, got %q", items[0].Source)
	}
	if items[0].Title == "" || items[0].URL == "" {
		t.Errorf("missing fields: %+v", items[0])
	}
	if items[0].PubTime.IsZero() {
		t.Errorf("PubTime should parse from the date field, got zero")
	}
}

func TestEastMoney_SinceFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body := `jQuery({"result":{"cmsArticleWebOld":[
			{"title":"old","url":"u","content":"","date":"2026-01-01 00:00:00"},
			{"title":"new","url":"u","content":"","date":"2026-07-01 00:00:00"}
		]}})`
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := NewEastMoney(EastMoneyConfig{
		Name: "t", SearchHost: srv.URL, SearchPath: "/search/jsonp", Timeout: 5 * time.Second,
	})
	since := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	items, err := p.Fetch(context.Background(), "x", since, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Title != "new" {
		t.Fatalf("expected only new, got %+v", items)
	}
}

func TestEastMoney_EmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`jQuery({"result":{"cmsArticleWebOld":[]}})`))
	}))
	defer srv.Close()
	p := NewEastMoney(EastMoneyConfig{
		Name: "t", SearchHost: srv.URL, SearchPath: "/search/jsonp", Timeout: 5 * time.Second,
	})
	items, err := p.Fetch(context.Background(), "x", time.Time{}, 10)
	if err != nil {
		t.Fatalf("empty result should not be an error: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("expected empty, got %d", len(items))
	}
}

func TestEastMoney_NonOKStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "rate limited", http.StatusTooManyRequests)
	}))
	defer srv.Close()
	p := NewEastMoney(EastMoneyConfig{
		Name: "t", SearchHost: srv.URL, SearchPath: "/search/jsonp", Timeout: 5 * time.Second,
	})
	_, err := p.Fetch(context.Background(), "x", time.Time{}, 10)
	if err == nil {
		t.Fatal("expected error on 429")
	}
}

func TestEastMoney_InvalidJSONP(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`not jsonp at all`))
	}))
	defer srv.Close()
	p := NewEastMoney(EastMoneyConfig{
		Name: "t", SearchHost: srv.URL, SearchPath: "/search/jsonp", Timeout: 5 * time.Second,
	})
	_, err := p.Fetch(context.Background(), "x", time.Time{}, 10)
	if err == nil {
		t.Fatal("expected error on invalid response")
	}
}

func TestEastMoney_Defaults(t *testing.T) {
	p := NewEastMoney(EastMoneyConfig{})
	if p.Name() != "eastmoney" {
		t.Errorf("expected name=eastmoney, got %q", p.Name())
	}
}