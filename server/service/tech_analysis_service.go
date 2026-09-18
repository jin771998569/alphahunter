package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/indicator"
	"alphahunter/model"
)

// TechAnalysisService orchestrates the G11.1 / G11.2 / G11.3 indicator
// pipeline over real kline data and persists the result to
// `tech_analysis_results` + `signal_points`.
//
// Two entry points:
//
//   - Analyze(ctx, tsCode, days) — production path: fetch kline from
//     MarketService, run pipeline, persist.
//   - RunPipeline(bars) — pure path used by tests: takes pre-fetched
//     bars and returns the result without touching DB / source. The
//     same function backs Analyze; Analyze just does the I/O around it.
type TechAnalysisService struct {
	db        *gorm.DB
	marketSvc *MarketService
	log       *zap.Logger
}

// NewTechAnalysisService wires the service.
//
// db and marketSvc must both be non-nil — panics otherwise so boot
// fails fast. log may be nil (noop).
func NewTechAnalysisService(db *gorm.DB, marketSvc *MarketService, log *zap.Logger) *TechAnalysisService {
	if db == nil {
		panic("service.TechAnalysisService: db is required")
	}
	if marketSvc == nil {
		panic("service.TechAnalysisService: marketSvc is required")
	}
	if log == nil {
		log = zap.NewNop()
	}
	return &TechAnalysisService{db: db, marketSvc: marketSvc, log: log}
}

// -----------------------------------------------------------------------------
// DTOs
// -----------------------------------------------------------------------------

// SignalSummary is the trimmed view of a signal/pattern sent over the
// API and stored in signal_points. Keeps wire format lean.
type SignalSummary struct {
	Index     int     `json:"index"`
	Type      string  `json:"type"`
	Source    string  `json:"source"`
	Direction string  `json:"direction"`
	Strength  float64 `json:"strength"`
	Note      string  `json:"note,omitempty"`
}

// Series is a float64 series whose JSON marshaling maps NaN / ±Inf
// to null. G24.4: indicator warmup bars legitimately carry NaN (MA20
// is undefined for the first 19 bars), but encoding/json refuses to
// marshal NaN — c.JSON failed with "json: unsupported value: NaN" and
// the handler returned 200 with an EMPTY body (and the persist upsert
// fed an empty string to the MySQL JSON column). Null keeps the
// "no value here" semantics; ECharts breaks the line at null points
// natively.
type Series []float64

func (s Series) MarshalJSON() ([]byte, error) {
	buf := make([]byte, 0, len(s)*8+2)
	buf = append(buf, '[')
	for i, v := range s {
		if i > 0 {
			buf = append(buf, ',')
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			buf = append(buf, "null"...)
			continue
		}
		b, err := json.Marshal(v)
		if err != nil {
			return nil, err
		}
		buf = append(buf, b...)
	}
	return append(buf, ']'), nil
}

// IndicatorTail holds the trailing N bars of the main indicators so
// the frontend can re-render the chart without re-querying. Length
// always equals len(bars) (NaN preserved as null for warmup bars).
type IndicatorTail struct {
	Bars  []OhlcBar `json:"bars,omitempty"`
	MA5   Series    `json:"ma5"`
	MA10  Series    `json:"ma10"`
	MA20  Series    `json:"ma20"`
	MACD  *MACDTail `json:"macd,omitempty"`
	KDJ   *KDJTail  `json:"kdj,omitempty"`
	BOLL  *BOLLTail `json:"boll,omitempty"`
	RSI14 Series    `json:"rsi14"`
}

// OhlcBar is one OHLCV bar in the trailing indicator window. Used by
// the K-line chart so the frontend can render candlesticks without
// re-querying kline_daily.
type OhlcBar struct {
	Date  string  `json:"date"`            // YYYY-MM-DD
	Open  float64 `json:"open"`
	High  float64 `json:"high"`
	Low   float64 `json:"low"`
	Close float64 `json:"close"`
	Vol   float64 `json:"vol"`
}

// MACDTail / KDJTail / BOLLTail trim the indicator result struct.
type MACDTail struct {
	DIF  Series `json:"dif"`
	DEA  Series `json:"dea"`
	Hist Series `json:"hist"`
}
type KDJTail struct {
	K Series `json:"k"`
	D Series `json:"d"`
	J Series `json:"j"`
}
type BOLLTail struct {
	Mid Series `json:"mid"`
	Up  Series `json:"up"`
	Dn  Series `json:"dn"`
}

// TechAnalysisResult is the full output of one analysis run.
type TechAnalysisResult struct {
	TSCode         string          `json:"ts_code"`
	TradeDate      time.Time       `json:"trade_date"`
	LastClose      *float64        `json:"last_close,omitempty"`
	CompositeScore float64         `json:"composite_score"`
	Recommendation string          `json:"recommendation"`
	Signals        []SignalSummary `json:"signals,omitempty"`
	Patterns       []SignalSummary `json:"patterns,omitempty"`
	IndicatorTail  *IndicatorTail  `json:"indicator_tail,omitempty"`
}

// TechAnalyzeRequest is the input to Analyze. Renamed from
// AnalyzeRequest to avoid collision with the LLM-driven
// service.AnalyzeRequest in analysis_service.go.
type TechAnalyzeRequest struct {
	TSCode string
	Days   int // lookback window in trading days; default 60, min 30, max 250
}

// -----------------------------------------------------------------------------
// Recommendation rule
// -----------------------------------------------------------------------------

// Recommend maps the composite score + any active bearish reversal
// patterns to a buy / hold / sell call. Score thresholds are
// deliberately generous — they're starting points the LLM (Phase G11.6)
// refines with news + fundamentals context.
func Recommend(score float64, patternDirs []string) string {
	// Bearish reversal pattern always overrides a mildly positive score.
	for _, d := range patternDirs {
		if d == model.DirectionBearish {
			if score < 0 {
				return model.RecommendationSell
			}
			return model.RecommendationHold
		}
	}
	switch {
	case score >= 30:
		return model.RecommendationBuy
	case score <= -30:
		return model.RecommendationSell
	default:
		return model.RecommendationHold
	}
}

// -----------------------------------------------------------------------------
// Kline adapter
// -----------------------------------------------------------------------------

// ExtractOHLC pulls close / high / low arrays out of KlineBar slices
// for the indicator package. Returns the trade-date of the last bar
// (used as the analysis as-of) and the count of bars actually
// returned. NaN-safe: missing decimal values are skipped (the
// indicator package will produce NaN for those positions).
func ExtractOHLC(bars []KlineBar) (closes, highs, lows []float64, lastDate time.Time, lastClose *float64) {
	n := len(bars)
	closes = make([]float64, n)
	highs = make([]float64, n)
	lows = make([]float64, n)
	for i, b := range bars {
		if b.Close.Valid {
			closes[i] = b.Close.Decimal.InexactFloat64()
		}
		if b.High.Valid {
			highs[i] = b.High.Decimal.InexactFloat64()
		}
		if b.Low.Valid {
			lows[i] = b.Low.Decimal.InexactFloat64()
		}
		if i == n-1 {
			lastDate = b.TradeTime
			if b.Close.Valid {
				v := b.Close.Decimal.InexactFloat64()
				lastClose = &v
			}
		}
	}
	return
}

// -----------------------------------------------------------------------------
// Pure pipeline
// -----------------------------------------------------------------------------

// RunPipeline runs the full indicator + signal + pattern pipeline
// over `bars` and returns a TechAnalysisResult. No DB I/O.
//
// The pipeline is:
//   1. Extract OHLC arrays.
//   2. Run MA / EMA / MACD / KDJ / BOLL / RSI.
//   3. Detect all signals in the trailing window.
//   4. Detect all patterns over the trailing lookback (60 bars).
//   5. Compute composite score.
//   6. Recommend based on score + patterns.
//
// Short inputs (< 30 bars) are returned with a zero score and
// ErrInsufficientBars — the caller can choose to retry with a
// larger lookback.
func (s *TechAnalysisService) RunPipeline(bars []KlineBar) (*TechAnalysisResult, error) {
	const minBars = 30
	if len(bars) < minBars {
		return nil, Wrap(
			fmt.Sprintf("RunPipeline:insufficient-bars:%d", len(bars)),
			ErrBadRequest,
		)
	}
	closes, highs, lows, lastDate, lastClose := ExtractOHLC(bars)
	idx := len(closes) - 1

	// Indicator series (needed for both chart tail + signal detection).
	ma5 := indicator.MA(closes, 5)
	ma10 := indicator.MA(closes, 10)
	ma20 := indicator.MA(closes, 20)
	macdRes := indicator.MACD(closes, 12, 26, 9)
	kdjRes := indicator.KDJ(highs, lows, closes, 9, 2, 2)
	bollRes := indicator.BOLL(closes, 20, 2)
	rsiRes := indicator.RSI(closes, 14)

	// Signals + patterns over the input.
	signals := indicator.DetectAll(closes, highs, lows, 5, 20)
	patterns := indicator.DetectAllPatterns(closes, 60)

	score := indicator.CompositeScore(signals, idx, 5)
	patDirs := make([]string, len(patterns))
	for i, p := range patterns {
		switch {
		case p.Bullish():
			patDirs[i] = model.DirectionBullish
		case p.Bearish():
			patDirs[i] = model.DirectionBearish
		default:
			patDirs[i] = model.DirectionNeutral
		}
	}
	rec := Recommend(score, patDirs)

	// Build summary slices for API consumers.
	sigSummaries := make([]SignalSummary, 0, len(signals))
	for _, e := range signals {
		dir := model.DirectionNeutral
		if e.Bullish() {
			dir = model.DirectionBullish
		} else if e.Bearish() {
			dir = model.DirectionBearish
		}
		sigSummaries = append(sigSummaries, SignalSummary{
			Index: e.Index, Type: e.Type, Source: model.SignalSourceIndicator,
			Direction: dir, Strength: e.Strength, Note: e.Note,
		})
	}
	patSummaries := make([]SignalSummary, 0, len(patterns))
	for _, p := range patterns {
		dir := model.DirectionNeutral
		if p.Bullish() {
			dir = model.DirectionBullish
		} else if p.Bearish() {
			dir = model.DirectionBearish
		}
		patSummaries = append(patSummaries, SignalSummary{
			Index: p.StartIdx, Type: p.Type, Source: model.SignalSourcePattern,
			Direction: dir, Strength: p.Confidence, Note: p.Note,
		})
	}

	tail := &IndicatorTail{
		Bars:  buildOhlcBars(bars),
		MA5:   Series(ma5),
		MA10:  Series(ma10),
		MA20:  Series(ma20),
		MACD:  &MACDTail{DIF: Series(macdRes.DIF), DEA: Series(macdRes.DEA), Hist: Series(macdRes.HIST)},
		KDJ:   &KDJTail{K: Series(kdjRes.K), D: Series(kdjRes.D), J: Series(kdjRes.J)},
		BOLL:  &BOLLTail{Mid: Series(bollRes.Mid), Up: Series(bollRes.Up), Dn: Series(bollRes.Dn)},
		RSI14: Series(rsiRes),
	}

	return &TechAnalysisResult{
		TSCode:         bars[0].TSCode,
		TradeDate:      lastDate,
		LastClose:      lastClose,
		CompositeScore: score,
		Recommendation: rec,
		Signals:        sigSummaries,
		Patterns:       patSummaries,
		IndicatorTail:  tail,
	}, nil
}

// -----------------------------------------------------------------------------
// Production path: fetch + run + persist
// -----------------------------------------------------------------------------

// Analyze fetches kline via MarketService, runs the pipeline, and
// persists the result + per-bar signals to the DB. Persistence is
// best-effort: a DB error is logged but does not fail the request,
// since the in-memory result is still useful for the API consumer.
func (s *TechAnalysisService) Analyze(ctx context.Context, req TechAnalyzeRequest) (*TechAnalysisResult, error) {
	if req.TSCode == "" {
		return nil, Wrap("Analyze:ts-code-empty", ErrBadRequest)
	}
	days := req.Days
	if days <= 0 {
		days = 60
	}
	if days < 30 {
		days = 30
	}
	if days > 250 {
		days = 250
	}
	end := time.Now()
	start := end.AddDate(0, 0, -days)
	bars, err := s.marketSvc.GetKline(ctx, req.TSCode, "daily", start, end)
	if err != nil {
		return nil, Wrap(fmt.Sprintf("Analyze:GetKline:%s", req.TSCode), err)
	}
	result, err := s.RunPipeline(bars)
	if err != nil {
		return nil, err
	}
	if perr := s.persist(ctx, result); perr != nil {
		s.log.Warn("persist tech analysis failed",
			zap.String("ts_code", req.TSCode),
			zap.Error(perr))
	}
	return result, nil
}

// persist writes the result to tech_analysis_results (upsert by
// ts_code+trade_date) and writes one row per signal/pattern to
// signal_points. Wrapped in a single transaction so partial writes
// don't leave the snapshot table inconsistent with the events table.
func (s *TechAnalysisService) persist(ctx context.Context, r *TechAnalysisResult) error {
	if s.db == nil {
		return errors.New("nil db")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var lastCloseDec decimal.NullDecimal
		if r.LastClose != nil {
			lastCloseDec = decimal.NullDecimal{
				Decimal: decimal.NewFromFloat(roundTo(*r.LastClose, 4)),
				Valid:   true,
			}
		}
		row := model.TechAnalysisResult{
			TSCode:         r.TSCode,
			TradeDate:      r.TradeDate,
			CompositeScore: decimal.NullDecimal{
				Decimal: decimal.NewFromFloat(roundTo(r.CompositeScore, 2)),
				Valid:   true,
			},
			Recommendation: r.Recommendation,
			SignalCount:    len(r.Signals),
			PatternCount:   len(r.Patterns),
			LastClose:      lastCloseDec,
		}
		// Upsert: ON DUPLICATE KEY UPDATE so re-running the same day
		// overwrites instead of erroring on the unique key.
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "ts_code"}, {Name: "trade_date"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"composite_score", "recommendation",
				"signal_count", "pattern_count", "last_close", "updated_at",
			}),
		}).Create(&row).Error; err != nil {
			return fmt.Errorf("upsert tech_analysis_results: %w", err)
		}
		// Indicator payload update via separate UPDATE so we don't
		// depend on GORM auto-creating a JSON default.
		if r.IndicatorTail != nil {
			payload, jerr := json.Marshal(r.IndicatorTail)
			if jerr != nil {
				return fmt.Errorf("marshal indicator_payload: %w", jerr)
			}
			if err := tx.Model(&model.TechAnalysisResult{}).
				Where("ts_code = ? AND trade_date = ?", r.TSCode, r.TradeDate).
				Update("indicator_payload", string(payload)).Error; err != nil {
				return fmt.Errorf("update indicator_payload: %w", err)
			}
		}
		// Replace signal_points for (ts_code, trade_date).
		if err := tx.Where("ts_code = ? AND trade_date = ?", r.TSCode, r.TradeDate).
			Delete(&model.SignalPoint{}).Error; err != nil {
			return fmt.Errorf("delete signal_points: %w", err)
		}
		all := append([]SignalSummary{}, r.Signals...)
		all = append(all, r.Patterns...)
		if len(all) > 0 {
			rows := make([]model.SignalPoint, 0, len(all))
			for _, e := range all {
				strDec := decimal.NullDecimal{
					Decimal: decimal.NewFromFloat(roundTo(e.Strength, 2)),
					Valid:   true,
				}
				rows = append(rows, model.SignalPoint{
					TSCode:     r.TSCode,
					TradeDate:  r.TradeDate,
					Source:     e.Source,
					SignalType: e.Type,
					Direction:  e.Direction,
					Strength:   strDec,
					Confidence: strDec,
					Note:       e.Note,
				})
			}
			if err := tx.Create(&rows).Error; err != nil {
				return fmt.Errorf("insert signal_points: %w", err)
			}
		}
		return nil
	})
}

// roundTo rounds f to `places` decimal places. Avoids pulling in
// shopspring/decimal for trivial display rounding inside the
// pipeline.
func roundTo(f float64, places int) float64 {
	if math.IsNaN(f) {
		return f
	}
	mult := math.Pow(10, float64(places))
	return math.Round(f*mult) / mult
}

// buildOhlcBars converts a slice of KlineBar to the slim OhlcBar
// shape used in the API payload. Date is rendered as YYYY-MM-DD so
// the frontend can use it directly as an xAxis category value
// without timezone gymnastics. Zero values appear when the source
// decimal was NULL — same convention as ExtractOHLC.
func buildOhlcBars(bars []KlineBar) []OhlcBar {
	out := make([]OhlcBar, 0, len(bars))
	for _, b := range bars {
		row := OhlcBar{
			Date: b.TradeTime.Format("2006-01-02"),
		}
		if b.Open.Valid {
			row.Open = b.Open.Decimal.InexactFloat64()
		}
		if b.High.Valid {
			row.High = b.High.Decimal.InexactFloat64()
		}
		if b.Low.Valid {
			row.Low = b.Low.Decimal.InexactFloat64()
		}
		if b.Close.Valid {
			row.Close = b.Close.Decimal.InexactFloat64()
		}
		if b.Vol.Valid {
			row.Vol = b.Vol.Decimal.InexactFloat64()
		}
		out = append(out, row)
	}
	return out
}