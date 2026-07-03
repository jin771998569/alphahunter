package indicator

import (
	"fmt"
	"math"
)

// -----------------------------------------------------------------------------
// Pattern types
// -----------------------------------------------------------------------------

const (
	PatternHeadShouldersTop    = "head_shoulders_top"
	PatternHeadShouldersBottom = "head_shoulders_bottom"
	PatternDoubleTop           = "double_top"
	PatternDoubleBottom        = "double_bottom"
	PatternTriangleAscending   = "triangle_ascending"
	PatternTriangleDescending  = "triangle_descending"
	PatternTriangleSymmetric   = "triangle_symmetric"
	PatternAscendingChannel    = "ascending_channel"
	PatternDescendingChannel   = "descending_channel"
)

// PatternEvent is a single detected chart pattern spanning a bar range.
//
// Unlike SignalEvent (which is point-in-time), patterns cover a range
// [StartIdx, EndIdx] and are scored with Confidence ∈ [0,1].
type PatternEvent struct {
	Type       string
	StartIdx   int     // first bar of the pattern
	EndIdx     int     // last bar of the pattern
	Confidence float64 // 0..1, geometry fit
	Note       string
}

// Bullish returns true for reversal patterns that imply upside.
func (p PatternEvent) Bullish() bool {
	switch p.Type {
	case PatternHeadShouldersBottom, PatternDoubleBottom,
		PatternTriangleAscending, PatternTriangleSymmetric,
		PatternAscendingChannel:
		return true
	}
	return false
}

// Bearish returns true for reversal patterns that imply downside.
func (p PatternEvent) Bearish() bool {
	switch p.Type {
	case PatternHeadShouldersTop, PatternDoubleTop,
		PatternTriangleDescending:
		return true
	}
	return false
}

// -----------------------------------------------------------------------------
// Internal extrema representation
// -----------------------------------------------------------------------------

type extremum struct {
	idx  int
	val  float64
	kind string // "peak" or "trough"
}

// findExtrema returns all interior local peaks and troughs, with a
// minimum `minDistance` (in bars) between consecutive extrema to filter
// noise. Bars at index 0 and len-1 are ignored (no neighbor on one side).
func findExtrema(prices []float64, minDistance int) []extremum {
	if minDistance < 1 {
		minDistance = 1
	}
	var exts []extremum
	lastExt := -minDistance
	for i := 1; i < len(prices)-1; i++ {
		if i-lastExt < minDistance {
			continue
		}
		switch {
		case prices[i] > prices[i-1] && prices[i] > prices[i+1]:
			exts = append(exts, extremum{idx: i, val: prices[i], kind: "peak"})
			lastExt = i
		case prices[i] < prices[i-1] && prices[i] < prices[i+1]:
			exts = append(exts, extremum{idx: i, val: prices[i], kind: "trough"})
			lastExt = i
		}
	}
	return exts
}

// splitExtrema partitions extrema into peaks and troughs, preserving order.
func splitExtrema(exts []extremum) (peaks, troughs []extremum) {
	for _, e := range exts {
		if e.kind == "peak" {
			peaks = append(peaks, e)
		} else {
			troughs = append(troughs, e)
		}
	}
	return
}

// linSlope returns the slope (Δval / Δidx) between the first and last
// extrema. Returns 0 if fewer than 2 extrema or Δidx is zero.
func linSlope(exts []extremum) float64 {
	if len(exts) < 2 {
		return 0
	}
	dx := float64(exts[len(exts)-1].idx - exts[0].idx)
	if dx == 0 {
		return 0
	}
	return (exts[len(exts)-1].val - exts[0].val) / dx
}

// -----------------------------------------------------------------------------
// Head and Shoulders (top / bottom)
// -----------------------------------------------------------------------------

// DetectHeadShoulders scans for a 5-extrema sequence
// peak-trough-peak-trough-peak (top) or trough-peak-trough-peak-trough (bottom)
// where the middle extremum is the extreme and the outer two are similar.
//
// `similarity` is the max relative difference allowed between the two
// outer extrema (e.g. 0.05 = 5%). `prominence` is the minimum relative
// prominence of the head vs the outer-shoulder average (e.g. 0.03 = 3%).
func DetectHeadShoulders(prices []float64, minDistance, similarity, prominence int) []PatternEvent {
	if similarity <= 0 {
		similarity = 5
	}
	if prominence <= 0 {
		prominence = 3
	}
	exts := findExtrema(prices, minDistance)
	var events []PatternEvent
	for i := 0; i+4 < len(exts); i++ {
		a, b, c, d, e := exts[i], exts[i+1], exts[i+2], exts[i+3], exts[i+4]
		// Top: peak - trough - peak - trough - peak, head (c) is highest.
		if a.kind == "peak" && b.kind == "trough" && c.kind == "peak" &&
			d.kind == "trough" && e.kind == "peak" &&
			c.val > a.val && c.val > e.val {
			avg := (a.val + e.val) / 2
			shoulderDiff := math.Abs(a.val-e.val) / avg
			headProm := (c.val - avg) / avg
			if shoulderDiff <= float64(similarity)/100 && headProm >= float64(prominence)/100 {
				conf := math.Min(1.0, headProm/(float64(prominence)/100))
				events = append(events, PatternEvent{
					Type:       PatternHeadShouldersTop,
					StartIdx:   a.idx,
					EndIdx:     e.idx,
					Confidence: conf,
					Note:       fmt.Sprintf("head %.2f shoulders %.2f/%.2f", c.val, a.val, e.val),
				})
			}
		}
		// Bottom: trough - peak - trough - peak - trough, head (c) is lowest.
		if a.kind == "trough" && b.kind == "peak" && c.kind == "trough" &&
			d.kind == "peak" && e.kind == "trough" &&
			c.val < a.val && c.val < e.val {
			avg := (a.val + e.val) / 2
			shoulderDiff := math.Abs(a.val-e.val) / avg
			headProm := (avg - c.val) / avg
			if shoulderDiff <= float64(similarity)/100 && headProm >= float64(prominence)/100 {
				conf := math.Min(1.0, headProm/(float64(prominence)/100))
				events = append(events, PatternEvent{
					Type:       PatternHeadShouldersBottom,
					StartIdx:   a.idx,
					EndIdx:     e.idx,
					Confidence: conf,
					Note:       fmt.Sprintf("head %.2f shoulders %.2f/%.2f", c.val, a.val, e.val),
				})
			}
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// Double Top / Double Bottom
// -----------------------------------------------------------------------------

// DetectDoubleTopBottom scans for two adjacent peaks (or troughs) at
// similar height with a meaningful trough (or peak) between them.
// `tolerance` is the max relative difference (e.g. 0.03 = 3%).
// `reversalDepth` is the minimum dip (as fraction of peak) required.
func DetectDoubleTopBottom(prices []float64, minDistance, tolerance, reversalDepth int) []PatternEvent {
	if tolerance <= 0 {
		tolerance = 3
	}
	if reversalDepth <= 0 {
		reversalDepth = 3
	}
	exts := findExtrema(prices, minDistance)
	var events []PatternEvent
	for i := 0; i+2 < len(exts); i++ {
		p1, t, p2 := exts[i], exts[i+1], exts[i+2]
		// Double top: peak - trough - peak.
		if p1.kind == "peak" && t.kind == "trough" && p2.kind == "peak" {
			diff := math.Abs(p1.val-p2.val) / math.Max(p1.val, p2.val)
			minPeak := math.Min(p1.val, p2.val)
			dip := (minPeak - t.val) / minPeak
			if diff <= float64(tolerance)/100 && dip >= float64(reversalDepth)/100 {
				conf := math.Min(1.0, dip/(float64(reversalDepth)/100))
				events = append(events, PatternEvent{
					Type:       PatternDoubleTop,
					StartIdx:   p1.idx,
					EndIdx:     p2.idx,
					Confidence: conf,
					Note:       fmt.Sprintf("peaks %.2f/%.2f dip %.2f", p1.val, p2.val, t.val),
				})
			}
		}
		// Double bottom: trough - peak - trough.
		if p1.kind == "trough" && t.kind == "peak" && p2.kind == "trough" {
			diff := math.Abs(p1.val-p2.val) / math.Min(p1.val, p2.val)
			maxTrough := math.Max(p1.val, p2.val)
			rise := (t.val - maxTrough) / maxTrough
			if diff <= float64(tolerance)/100 && rise >= float64(reversalDepth)/100 {
				conf := math.Min(1.0, rise/(float64(reversalDepth)/100))
				events = append(events, PatternEvent{
					Type:       PatternDoubleBottom,
					StartIdx:   p1.idx,
					EndIdx:     p2.idx,
					Confidence: conf,
					Note:       fmt.Sprintf("troughs %.2f/%.2f peak %.2f", p1.val, p2.val, t.val),
				})
			}
		}
	}
	return events
}

// -----------------------------------------------------------------------------
// Triangle (ascending / descending / symmetric)
// -----------------------------------------------------------------------------

// DetectTriangle looks at the last `lookback` bars and classifies the
// geometry of the most recent peaks / troughs:
//
//   - ascending:    troughs rising, peaks roughly flat or rising slower
//   - descending:   peaks falling, troughs roughly flat or falling slower
//   - symmetric:    troughs rising AND peaks falling (converging)
//
// Requires ≥ 2 peaks and ≥ 2 troughs in the window. The peakSlope /
// troughSlope signs drive classification; convergence is measured by
// how much the high-low range narrowed from the first half to the
// second half of the window.
func DetectTriangle(prices []float64, lookback int) []PatternEvent {
	if lookback < 10 {
		return nil
	}
	n := len(prices)
	start := n - lookback
	if start < 0 {
		start = 0
	}
	exts := findExtrema(prices[start:], 3)
	peaks, troughs := splitExtrema(exts)
	if len(peaks) < 2 || len(troughs) < 2 {
		return nil
	}
	pSlope := linSlope(peaks)
	tSlope := linSlope(troughs)
	// Offset peak/trough indices back into the original series.
	for i := range peaks {
		peaks[i].idx += start
	}
	for i := range troughs {
		troughs[i].idx += start
	}
	// Convergence: ratio of (last - first) high-low range narrowing.
	half := (lookback) / 2
	if half < 3 {
		half = 3
	}
	earlyHi, earlyLo := extremes(prices[start:start+half], prices[start:start+half])
	lateHi, lateLo := extremes(prices[n-half:], prices[n-half:])
	earlyRange := earlyHi - earlyLo
	lateRange := lateHi - lateLo
	if earlyRange <= 0 || lateRange <= 0 {
		return nil
	}
	convergence := 1 - lateRange/earlyRange
	if convergence < 0 {
		convergence = 0
	}
	conf := math.Min(1.0, convergence)
	last := PatternEvent{
		StartIdx: start, EndIdx: n - 1, Confidence: conf,
	}
	switch {
	case tSlope > 0 && pSlope < 0:
		last.Type = PatternTriangleSymmetric
		last.Note = fmt.Sprintf("converging, peak slope %.4f trough slope %.4f", pSlope, tSlope)
		return []PatternEvent{last}
	case tSlope > 0 && pSlope >= 0 && pSlope <= tSlope:
		last.Type = PatternTriangleAscending
		last.Note = fmt.Sprintf("higher lows, peak slope %.4f trough slope %.4f", pSlope, tSlope)
		return []PatternEvent{last}
	case pSlope < 0 && tSlope <= 0 && tSlope >= pSlope:
		last.Type = PatternTriangleDescending
		last.Note = fmt.Sprintf("lower highs, peak slope %.4f trough slope %.4f", pSlope, tSlope)
		return []PatternEvent{last}
	}
	return nil
}

// -----------------------------------------------------------------------------
// Trend channel
// -----------------------------------------------------------------------------

// DetectTrendChannel looks at the last `lookback` bars and classifies
// them as an ascending or descending channel when the peaks and troughs
// are roughly parallel (both rising or both falling with similar slope).
func DetectTrendChannel(prices []float64, lookback int) []PatternEvent {
	if lookback < 10 {
		return nil
	}
	n := len(prices)
	start := n - lookback
	if start < 0 {
		start = 0
	}
	exts := findExtrema(prices[start:], 3)
	peaks, troughs := splitExtrema(exts)
	if len(peaks) < 2 || len(troughs) < 2 {
		return nil
	}
	pSlope := linSlope(peaks)
	tSlope := linSlope(troughs)
	// Slope similarity: ratio of smaller to larger slope magnitude.
	absP := math.Abs(pSlope)
	absT := math.Abs(tSlope)
	if absP == 0 || absT == 0 {
		return nil
	}
	sim := math.Min(absP, absT) / math.Max(absP, absT)
	if sim < 0.5 {
		return nil // not parallel enough
	}
	conf := sim
	switch {
	case pSlope > 0 && tSlope > 0:
		return []PatternEvent{{
			Type: PatternAscendingChannel, StartIdx: start, EndIdx: n - 1,
			Confidence: conf,
			Note:       fmt.Sprintf("parallel up-slope, peak %.4f trough %.4f", pSlope, tSlope),
		}}
	case pSlope < 0 && tSlope < 0:
		return []PatternEvent{{
			Type: PatternDescendingChannel, StartIdx: start, EndIdx: n - 1,
			Confidence: conf,
			Note:       fmt.Sprintf("parallel down-slope, peak %.4f trough %.4f", pSlope, tSlope),
		}}
	}
	return nil
}

// -----------------------------------------------------------------------------
// All-patterns convenience
// -----------------------------------------------------------------------------

// DetectAllPatterns runs every detector with reasonable defaults and
// returns a merged list. `minDistance`, `similarity`, `prominence`,
// `tolerance`, `reversalDepth` are passed through to the corresponding
// detectors; non-positive values fall back to the detector default.
func DetectAllPatterns(prices []float64, lookback int) []PatternEvent {
	if minDistance, similarity, prominence, tolerance, reversalDepth := 0, 0, 0, 0, 0; true {
		// Defaults baked into detectors; ignore unused locals above.
		_ = minDistance
		_ = similarity
		_ = prominence
		_ = tolerance
		_ = reversalDepth
	}
	all := make([]PatternEvent, 0, 8)
	all = append(all, DetectHeadShoulders(prices, 0, 0, 0)...)
	all = append(all, DetectDoubleTopBottom(prices, 0, 0, 0)...)
	if lookback > 0 {
		all = append(all, DetectTriangle(prices, lookback)...)
		all = append(all, DetectTrendChannel(prices, lookback)...)
	}
	return all
}