package service

import (
	"math"

	"alphahunter/service/prompt"
)

// ToTechAnalysisPayload converts a TechAnalysisResult into the slim
// prompt.TechAnalysisPayload that goes into the LLM prompt context.
//
// The full result (60-bar indicator series + raw signals + patterns)
// is too large for a prompt budget, so we extract just:
//
//   - the composite score + recommendation (single numbers / token)
//   - the last-bar indicator values (one float per indicator)
//   - the top-5 most-recent signals
//   - the top-3 highest-confidence patterns
//
// NaN last-bar values are dropped to keep the prompt clean. The
// caller decides whether to include the payload at all (it should
// only be present when the TechAnalysisService is wired).
func ToTechAnalysisPayload(r *TechAnalysisResult) *prompt.TechAnalysisPayload {
	if r == nil {
		return nil
	}
	lastIdx := -1
	if r.IndicatorTail != nil && len(r.IndicatorTail.MA5) > 0 {
		lastIdx = len(r.IndicatorTail.MA5) - 1
	}
	// lastOrZero returns the last-bar value rounded to 4 decimals, or
	// (0, false) if the index is out of range or the value is NaN.
	lastOrZero := func(s []float64) (float64, bool) {
		if lastIdx < 0 || lastIdx >= len(s) {
			return 0, false
		}
		v := s[lastIdx]
		if math.IsNaN(v) {
			return 0, false
		}
		return math.Round(v*10000) / 10000, true
	}

	lastInd := map[string]float64{}
	if r.IndicatorTail != nil {
		if v, ok := lastOrZero(r.IndicatorTail.MA5); ok {
			lastInd["ma5"] = v
		}
		if v, ok := lastOrZero(r.IndicatorTail.MA10); ok {
			lastInd["ma10"] = v
		}
		if v, ok := lastOrZero(r.IndicatorTail.MA20); ok {
			lastInd["ma20"] = v
		}
		if r.IndicatorTail.MACD != nil {
			if v, ok := lastOrZero(r.IndicatorTail.MACD.DIF); ok {
				lastInd["macd_dif"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.MACD.DEA); ok {
				lastInd["macd_dea"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.MACD.Hist); ok {
				lastInd["macd_hist"] = v
			}
		}
		if r.IndicatorTail.KDJ != nil {
			if v, ok := lastOrZero(r.IndicatorTail.KDJ.K); ok {
				lastInd["kdj_k"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.KDJ.D); ok {
				lastInd["kdj_d"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.KDJ.J); ok {
				lastInd["kdj_j"] = v
			}
		}
		if r.IndicatorTail.BOLL != nil {
			if v, ok := lastOrZero(r.IndicatorTail.BOLL.Mid); ok {
				lastInd["boll_mid"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.BOLL.Up); ok {
				lastInd["boll_up"] = v
			}
			if v, ok := lastOrZero(r.IndicatorTail.BOLL.Dn); ok {
				lastInd["boll_dn"] = v
			}
		}
		if v, ok := lastOrZero(r.IndicatorTail.RSI14); ok {
			lastInd["rsi14"] = v
		}
	}

	// Top signals — last 5, newest first.
	signals := make([]prompt.TechSignalItem, 0, 5)
	{
		limit := 5
		start := len(r.Signals) - limit
		if start < 0 {
			start = 0
		}
		for i := len(r.Signals) - 1; i >= start; i-- {
			s := r.Signals[i]
			signals = append(signals, prompt.TechSignalItem{
				Type:      s.Type,
				Direction: s.Direction,
				Strength:  s.Strength,
				Note:      s.Note,
			})
		}
	}

	// Top patterns — highest confidence first, cap at 3.
	patterns := make([]prompt.TechSignalItem, 0, 3)
	{
		sorted := make([]SignalSummary, len(r.Patterns))
		copy(sorted, r.Patterns)
		// Insertion sort by strength desc (n is tiny, so O(n^2) is fine).
		for i := 1; i < len(sorted); i++ {
			for j := i; j > 0 && sorted[j-1].Strength < sorted[j].Strength; j-- {
				sorted[j-1], sorted[j] = sorted[j], sorted[j-1]
			}
		}
		limit := 3
		if len(sorted) < limit {
			limit = len(sorted)
		}
		for i := 0; i < limit; i++ {
			p := sorted[i]
			patterns = append(patterns, prompt.TechSignalItem{
				Type:      p.Type,
				Direction: p.Direction,
				Strength:  p.Strength,
				Note:      p.Note,
			})
		}
	}

	return &prompt.TechAnalysisPayload{
		CompositeScore: math.Round(r.CompositeScore*100) / 100,
		Recommendation: r.Recommendation,
		LastIndicators: lastInd,
		Signals:        signals,
		Patterns:       patterns,
	}
}