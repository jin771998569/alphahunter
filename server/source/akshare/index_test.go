package akshare

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// fakeClistServer mocks eastmoney clist endpoints (shared by index
// and industry tests).
func fakeClistServer(t *testing.T, status int, body string, assert func(r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if assert != nil {
			assert(r)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
}

// ---- FetchIndexList ----

func TestSource_FetchIndexList_Success(t *testing.T) {
	body := `{
		"rc": 0, "rt": 6,
		"data": {
			"total": 3,
			"diff": [
				{"f12": "000300", "f13": 1, "f14": "\u6caa\u6df1300"},
				{"f12": "000905", "f13": 1, "f14": "\u4e2d\u8bc1500"},
				{"f12": "399001", "f13": 0, "f14": "\u6df1\u8bc1\u6210\u6307"}
			]
		}
	}`
	var seenFs string
	srv := fakeClistServer(t, 200, body, func(r *http.Request) {
		seenFs = r.URL.Query().Get("fs")
	})
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	indices, err := s.FetchIndexList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(indices) != 3 {
		t.Fatalf("expected 3 indices, got %d", len(indices))
	}
	if !strings.Contains(seenFs, "m:1 s:2") || !strings.Contains(seenFs, "m:0 s:2") {
		t.Errorf("expected fs to include SH+SZ, got %q", seenFs)
	}

	// Build map for order-independent assertions.
	byCode := make(map[string]model.IndexBasic, len(indices))
	for _, i := range indices {
		byCode[i.TSCode] = i
	}

	hs := byCode["000300.SH"]
	if hs.Name != "沪深300" {
		t.Errorf("hs name wrong: %q", hs.Name)
	}
	if !hs.Market.Valid || hs.Market.String != "SH" {
		t.Errorf("hs market wrong: %+v", hs.Market)
	}
	if hs.IsActive != 1 {
		t.Errorf("hs is_active wrong: %d", hs.IsActive)
	}
	if _, ok := byCode["399001.SZ"]; !ok {
		t.Errorf("SZ index missing in result")
	}
}

func TestSource_FetchIndexList_Empty(t *testing.T) {
	srv := fakeClistServer(t, 200, `{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndexList(context.Background())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestSource_FetchIndexList_MissingName(t *testing.T) {
	// Row missing f14 should be skipped silently.
	body := `{"rc":0,"rt":6,"data":{"total":2,"diff":[
		{"f12":"000300","f13":1,"f14":"\u6caa\u6df1300"},
		{"f12":"000905","f13":1}
	]}}`
	srv := fakeClistServer(t, 200, body, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	indices, err := s.FetchIndexList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(indices) != 1 {
		t.Fatalf("expected 1 index (bad row skipped), got %d", len(indices))
	}
}

func TestSource_FetchIndexList_NonZeroRC(t *testing.T) {
	srv := fakeClistServer(t, 200, `{"rc":1,"rt":6}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndexList(context.Background())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on rc=1, got %v", err)
	}
}

func TestSource_FetchIndexList_GarbageJSON(t *testing.T) {
	srv := fakeClistServer(t, 200, "not json", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndexList(context.Background())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on bad JSON, got %v", err)
	}
}

func TestSource_FetchIndexList_5xx(t *testing.T) {
	srv := fakeClistServer(t, 500, "", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndexList(context.Background())
	if !source.IsRetryable(err) {
		t.Fatalf("expected retryable on 500, got %v", err)
	}
}

// guard against unused import.
var _ = strings.Contains
