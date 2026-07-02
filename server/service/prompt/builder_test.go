package prompt_test

import (
	"encoding/json"
	"strings"
	"testing"

	"alphahunter/model"
	"alphahunter/service/prompt"
)

func TestBuild_IncludesAsOfInUserMessage(t *testing.T) {
	sys, user := prompt.Build(prompt.AnalysisContext{
		TSCode:    "600519.SH",
		StockName: "贵州茅台",
		AsOf:      "2026-07-03T00:00:00+08:00",
	})
	if !strings.Contains(sys, "JSON") {
		t.Fatal("system prompt should mention JSON schema")
	}
	if !strings.Contains(user, "as_of=2026-07-03T00:00:00+08:00") {
		t.Fatalf("user prompt should embed as_of, got:\n%s", user)
	}
	if !strings.Contains(user, "600519.SH") {
		t.Fatalf("user prompt should embed ts_code, got:\n%s", user)
	}
	if !strings.Contains(user, "贵州茅台") {
		t.Fatalf("user prompt should embed stock name, got:\n%s", user)
	}
}

func TestBuild_EmptyContextStillValid(t *testing.T) {
	_, user := prompt.Build(prompt.AnalysisContext{TSCode: "x", AsOf: "now"})
	if !strings.Contains(user, `"ts_code": "x"`) {
		t.Fatalf("expected ts_code in user, got:\n%s", user)
	}
}

func TestBuildFromJSON_RoundTrip(t *testing.T) {
	ctxJSON := `{"ts_code":"000001.SZ","stock_name":"PingAn"}`
	_, user := prompt.BuildFromJSON(ctxJSON, "2026-07-03")
	if !strings.Contains(user, "PingAn") {
		t.Fatalf("expected context content in user, got:\n%s", user)
	}
	if !strings.Contains(user, "as_of=2026-07-03") {
		t.Fatalf("expected as_of in user, got:\n%s", user)
	}
	// Verify the JSON inside user is still valid (round-trips).
	start := strings.Index(user, "{")
	if start < 0 {
		t.Fatalf("no { in user: %q", user)
	}
	// Locate matching closing brace via json decoder.
	dec := json.NewDecoder(strings.NewReader(user[start:]))
	var any any
	if err := dec.Decode(&any); err != nil {
		t.Fatalf("user JSON invalid: %v\n%s", err, user)
	}
}

func TestParseDashboard_Success(t *testing.T) {
	raw := `{
		"score": 78,
		"action": "buy",
		"trend": "bull",
		"confidence": 0.7,
		"summary": "earnings beat, momentum strong",
		"key_points": ["Q3 revenue +20%", "AI exposure growing"],
		"risks": [{"title": "valuation", "severity": 3}],
		"catalysts": [{"title": "new product", "magnitude": 4}],
		"reasoning": "## Why\nStrong fundamentals"
	}`
	got, err := prompt.ParseDashboard(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Score != 78 || got.Action != "buy" || got.Trend != "bull" {
		t.Fatalf("unexpected top-level: %+v", got)
	}
	if got.Confidence < 0.69 || got.Confidence > 0.71 {
		t.Fatalf("unexpected confidence: %v", got.Confidence)
	}
	if len(got.Risks) != 1 || got.Risks[0].Severity != 3 {
		t.Fatalf("unexpected risks: %+v", got.Risks)
	}
}

func TestParseDashboard_StripsCodeFence(t *testing.T) {
	raw := "```json\n{\"score\": 50, \"action\": \"hold\"}\n```"
	got, err := prompt.ParseDashboard(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Score != 50 || got.Action != "hold" {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestParseDashboard_StripsProseAround(t *testing.T) {
	raw := "Here you go:\n{\"score\": 60, \"action\": \"watch\", \"trend\": \"sideways\"}\nDone."
	got, err := prompt.ParseDashboard(raw)
	if err != nil {
		t.Fatalf("unexpected err: %v", err)
	}
	if got.Score != 60 || got.Action != "watch" || got.Trend != "sideways" {
		t.Fatalf("unexpected: %+v", got)
	}
}

func TestParseDashboard_BadJSONReturnsError(t *testing.T) {
	raw := "this is not JSON at all"
	_, err := prompt.ParseDashboard(raw)
	if err == nil {
		t.Fatal("expected error on bad JSON")
	}
	if !strings.Contains(err.Error(), "parse dashboard") {
		t.Fatalf("expected wrapped error, got %v", err)
	}
}

func TestParseDashboard_EmptyJSONReturnsError(t *testing.T) {
	_, err := prompt.ParseDashboard("")
	if err == nil {
		t.Fatal("expected error on empty")
	}
}

func TestValidAction(t *testing.T) {
	cases := map[string]bool{
		"buy": true, "hold": true, "sell": true, "watch": true, "skip": true,
		"":     true, // empty is allowed (=LLM didn't fill)
		"long": false, "买入": false, "BUY": false,
	}
	for in, want := range cases {
		if got := model.ValidAction(in); got != want {
			t.Errorf("ValidAction(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestValidTrend(t *testing.T) {
	cases := map[string]bool{
		"bull": true, "bear": true, "sideways": true, "": true,
		"up": false, "震荡": false,
	}
	for in, want := range cases {
		if got := model.ValidTrend(in); got != want {
			t.Errorf("ValidTrend(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestAnalysisReportTableName(t *testing.T) {
	if got := (model.AnalysisReport{}).TableName(); got != "analysis_reports" {
		t.Fatalf("unexpected table name: %q", got)
	}
}