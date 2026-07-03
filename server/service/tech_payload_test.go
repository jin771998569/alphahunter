package service

import (
	"testing"

	"alphahunter/model"
)

// TestToTechAnalysisPayload_Nil covers the nil-input short-circuit.
func TestToTechAnalysisPayload_Nil(t *testing.T) {
	if got := ToTechAnalysisPayload(nil); got != nil {
		t.Fatalf("nil input should yield nil, got %+v", got)
	}
}

// TestToTechAnalysisPayload_PicksUpFields verifies the converter
// pulls last-bar indicators + recent signals + top patterns into the
// slim payload shape.
func TestToTechAnalysisPayload_PicksUpFields(t *testing.T) {
	r := &TechAnalysisResult{
		TSCode:         "000001.SZ",
		CompositeScore: 42.5,
		Recommendation: model.RecommendationBuy,
		IndicatorTail: &IndicatorTail{
			MA5:   []float64{10, 11, 12},
			MA10:  []float64{9, 10, 11},
			MA20:  []float64{8, 9, 10},
			MACD:  &MACDTail{DIF: []float64{0.1, 0.2, 0.3}, DEA: []float64{0.05, 0.1, 0.15}, Hist: []float64{0.1, 0.2, 0.3}},
			KDJ:   &KDJTail{K: []float64{50, 60, 70}, D: []float64{50, 55, 60}, J: []float64{50, 70, 90}},
			BOLL:  &BOLLTail{Mid: []float64{9, 10, 11}, Up: []float64{11, 12, 13}, Dn: []float64{7, 8, 9}},
			RSI14: []float64{50, 60, 75},
		},
		Signals: []SignalSummary{
			{Index: 0, Type: "ma_golden_cross", Source: model.SignalSourceIndicator, Direction: model.DirectionBullish, Strength: 1.0, Note: "old signal"},
			{Index: 1, Type: "ma_death_cross", Source: model.SignalSourceIndicator, Direction: model.DirectionBearish, Strength: 1.0, Note: "more recent"},
			{Index: 2, Type: "rsi_overbought", Source: model.SignalSourceIndicator, Direction: model.DirectionBearish, Strength: 0.5},
		},
		Patterns: []SignalSummary{
			{Type: "double_top", Source: model.SignalSourcePattern, Direction: model.DirectionBearish, Strength: 0.6},
			{Type: "head_shoulders_top", Source: model.SignalSourcePattern, Direction: model.DirectionBearish, Strength: 0.9},
			{Type: "ascending_channel", Source: model.SignalSourcePattern, Direction: model.DirectionBullish, Strength: 0.4},
		},
	}
	got := ToTechAnalysisPayload(r)
	if got == nil {
		t.Fatal("got nil payload")
	}
	if got.Recommendation != model.RecommendationBuy {
		t.Fatalf("recommendation = %s, want buy", got.Recommendation)
	}
	if got.CompositeScore != 42.5 {
		t.Fatalf("score = %v, want 42.5", got.CompositeScore)
	}
	if v, ok := got.LastIndicators["ma5"]; !ok || v != 12 {
		t.Fatalf("ma5 = %v (ok=%v), want 12", v, ok)
	}
	if v, ok := got.LastIndicators["macd_dif"]; !ok || v != 0.3 {
		t.Fatalf("macd_dif = %v (ok=%v), want 0.3", v, ok)
	}
	if v, ok := got.LastIndicators["rsi14"]; !ok || v != 75 {
		t.Fatalf("rsi14 = %v (ok=%v), want 75", v, ok)
	}
	// Most recent signal first → rsi_overbought (last in input).
	if len(got.Signals) == 0 || got.Signals[0].Type != "rsi_overbought" {
		t.Fatalf("signals[0] = %+v, want rsi_overbought", got.Signals)
	}
	// Pattern sorted by strength desc → head_shoulders_top first.
	if len(got.Patterns) == 0 || got.Patterns[0].Type != "head_shoulders_top" {
		t.Fatalf("patterns[0] = %+v, want head_shoulders_top", got.Patterns)
	}
	// Patterns capped at 3 — all three should be present.
	if len(got.Patterns) != 3 {
		t.Fatalf("expected 3 patterns (cap), got %d", len(got.Patterns))
	}
}

// TestToTechAnalysisPayload_NoIndicators exercises the path where
// the result has no IndicatorTail — last_indicators should be an
// empty map (not nil, not panic).
func TestToTechAnalysisPayload_NoIndicators(t *testing.T) {
	r := &TechAnalysisResult{
		TSCode:         "X",
		CompositeScore: 0,
		Recommendation: model.RecommendationHold,
	}
	got := ToTechAnalysisPayload(r)
	if got == nil {
		t.Fatal("got nil payload")
	}
	if got.LastIndicators == nil {
		t.Fatal("LastIndicators should be empty map, not nil")
	}
	if len(got.LastIndicators) != 0 {
		t.Fatalf("expected 0 indicators, got %d", len(got.LastIndicators))
	}
}

// TestToTechAnalysisPayload_NaNLastBar verifies NaN last-bar values
// are dropped (so the prompt stays clean of NaNs that confuse the LLM).
func TestToTechAnalysisPayload_NaNLastBar(t *testing.T) {
	r := &TechAnalysisResult{
		TSCode:         "X",
		CompositeScore: 0,
		Recommendation: model.RecommendationHold,
		IndicatorTail: &IndicatorTail{
			MA5:  []float64{10, 20, 30, 40, 50}, // last = 50, OK
			MA20: []float64{1, 2, 3, 4, 5},      // last = 5, OK
			// RSI not yet warmed up — last NaN
		},
	}
	got := ToTechAnalysisPayload(r)
	if v, ok := got.LastIndicators["ma5"]; !ok || v != 50 {
		t.Fatalf("ma5 = %v (ok=%v), want 50", v, ok)
	}
	if v, ok := got.LastIndicators["ma20"]; !ok || v != 5 {
		t.Fatalf("ma20 = %v (ok=%v), want 5", v, ok)
	}
	if _, ok := got.LastIndicators["rsi14"]; ok {
		t.Fatalf("rsi14 should be absent (NaN last-bar)")
	}
}