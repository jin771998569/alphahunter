package akshare

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// ---- FetchIndustryList ----

func TestSource_FetchIndustryList_Success(t *testing.T) {
	body := `{
		"rc": 0, "rt": 6,
		"data": {
			"total": 4,
			"diff": [
				{"f12": "BK0438", "f14": "\u94f6\u884c"},
				{"f12": "BK0451", "f14": "\u623f\u5730\u4ea7"},
				{"f12": "BK0475", "f14": "\u533b\u836f\u751f\u7269"},
				{"f12": "BK0481", "f14": "\u7535\u5b50"}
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

	inds, err := s.FetchIndustryList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(inds) != 4 {
		t.Fatalf("expected 4 industries, got %d", len(inds))
	}
	if !strings.Contains(seenFs, "m:90 t:2") {
		t.Errorf("expected fs to include m:90 t:2, got %q", seenFs)
	}

	// All should be level=1 with NULL parent.
	byCode := make(map[string]model.Industry, len(inds))
	for _, ind := range inds {
		byCode[ind.Code] = ind
		if ind.Level != 1 {
			t.Errorf("%s: level should be 1, got %d", ind.Code, ind.Level)
		}
		if ind.ParentCode.Valid {
			t.Errorf("%s: parent_code should be NULL for level-1, got %+v", ind.Code, ind.ParentCode)
		}
	}

	bank := byCode["BK0438"]
	if bank.Name != "银行" {
		t.Errorf("bank name wrong: %q", bank.Name)
	}
	if _, ok := byCode["BK0475"]; !ok {
		t.Error("医药生物 missing")
	}
}

func TestSource_FetchIndustryList_Empty(t *testing.T) {
	srv := fakeClistServer(t, 200, `{"rc":0,"rt":6,"data":{"total":0,"diff":[]}}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndustryList(context.Background())
	if !errors.Is(err, source.ErrNoData) {
		t.Fatalf("expected ErrNoData, got %v", err)
	}
}

func TestSource_FetchIndustryList_MissingCode(t *testing.T) {
	// Row missing f12 should be skipped silently.
	body := `{"rc":0,"rt":6,"data":{"total":2,"diff":[
		{"f12":"BK0438","f14":"\u94f6\u884c"},
		{"f14":"\u623f\u5730\u4ea7"}
	]}}`
	srv := fakeClistServer(t, 200, body, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	inds, err := s.FetchIndustryList(context.Background())
	if err != nil {
		t.Fatalf("expected ok, got %v", err)
	}
	if len(inds) != 1 {
		t.Fatalf("expected 1 industry (bad row skipped), got %d", len(inds))
	}
}

func TestSource_FetchIndustryList_NonZeroRC(t *testing.T) {
	srv := fakeClistServer(t, 200, `{"rc":1,"rt":6}`, nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndustryList(context.Background())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on rc=1, got %v", err)
	}
}

func TestSource_FetchIndustryList_GarbageJSON(t *testing.T) {
	srv := fakeClistServer(t, 200, "not json", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndustryList(context.Background())
	if !source.IsTransient(err) {
		t.Fatalf("expected transient on bad JSON, got %v", err)
	}
}

func TestSource_FetchIndustryList_5xx(t *testing.T) {
	srv := fakeClistServer(t, 502, "", nil)
	defer srv.Close()
	s := New(DefaultClientConfig(), zap.NewNop())
	restore := pointClientAtTestServer(t, s, srv.URL)
	defer restore()

	_, err := s.FetchIndustryList(context.Background())
	if !source.IsRetryable(err) {
		t.Fatalf("expected retryable on 502, got %v", err)
	}
}
