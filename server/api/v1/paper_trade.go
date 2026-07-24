package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"alphahunter/middleware"
	"alphahunter/service"
)

// PaperTradeHandler bundles paper-trade analytics endpoints
// (Phase G20.3a). Read-only over the G7 portfolio /
// position / position_transaction + kline_daily tables;
// no write paths. All endpoints are 503-equivalent (404
// here) when no paper portfolio exists yet — the G20.2
// cron auto-creates one on first tick, but if the user
// never enabled ai_pick_sync + auto_trade_sync, the paper
// portfolio is still seeded by EnsurePaperPortfolio on
// first call (so this 404 effectively becomes "no trades
// yet" rather than "no portfolio").
type PaperTradeHandler struct {
	svc *service.PaperTradeService
}

func NewPaperTradeHandler(svc *service.PaperTradeService) *PaperTradeHandler {
	return &PaperTradeHandler{svc: svc}
}

// GetPaperTradeSummary GET /api/v1/paper-trade/summary
//
// Returns the current paper portfolio snapshot
// (positions + transactions + P&L). Handler maps:
//   200 + summary on success
//   401 if no authenticated user
//   503 if PaperTradeService is nil (db unavailable)
func (h *PaperTradeHandler) GetPaperTradeSummary(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("paper-trade:no-user", service.ErrUnauthorized))
		return
	}
	if h.svc == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("paper-trade service not initialized"))
		return
	}
	summary, err := h.svc.Summary(c.Request.Context(), uid)
	if err != nil {
		writeServiceError(c, "PaperTrade.Summary", err)
		return
	}
	c.JSON(http.StatusOK, summary)
}

// GetPaperTradeWinRate GET /api/v1/paper-trade/win-rate?days=N&min_confidence=X
//
// days defaults to 5 (one trading week), clamped to [1, 60].
// min_confidence (G20.3 ext) defaults to 0 (no filter),
// clamped to [0, 1]. When > 0, only signals whose
// ai_pick.confidence >= min_confidence are counted. Useful
// for the "do high-confidence picks actually win more?"
// analyst question.
//
// Returns 200 + report on success; 400 on bad params;
// 404 if there are no auto-trades in the filtered set
// (effectively "no signal history" — the analyst gets a
// clean empty report rather than 200 with all-zero data).
func (h *PaperTradeHandler) GetPaperTradeWinRate(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("paper-trade:no-user", service.ErrUnauthorized))
		return
	}
	if h.svc == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("paper-trade service not initialized"))
		return
	}
	days, err := parseOptionalInt(c, "days", 5)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	minConfidence, err := parseOptionalConfidence(c)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	report, err := h.svc.WinRate(c.Request.Context(), uid, days, minConfidence)
	if err != nil {
		writeServiceError(c, "PaperTrade.WinRate", err)
		return
	}
	if report.TotalSignals == 0 {
		// Empty history — 404 keeps the UI honest about
		// "no data yet" rather than rendering a confusing
		// 100% win-rate on zero signals.
		writeError(c, http.StatusNotFound,
			errors.New("no auto-trade signals in window"))
		return
	}
	c.JSON(http.StatusOK, report)
}

// GetPaperTradeEquityCurve GET /api/v1/paper-trade/equity-curve?days=N&min_confidence=X
//
// days defaults to 30, clamped to [1, 180]. min_confidence
// (G20.3 ext) defaults to 0 (no filter), clamped to [0, 1].
// When > 0, only auto-trade transactions whose
// ai_pick.confidence >= min_confidence are replayed; manual
// trades always pass through.
//
// Returns 200 + slice of {date, total_value, bench_value}
// points, oldest first. BenchValue is 0 when no 沪深 300
// kline data is available (the frontend renders the paper
// line alone in that case).
func (h *PaperTradeHandler) GetPaperTradeEquityCurve(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("paper-trade:no-user", service.ErrUnauthorized))
		return
	}
	if h.svc == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("paper-trade service not initialized"))
		return
	}
	days, err := parseOptionalInt(c, "days", 30)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	minConfidence, err := parseOptionalConfidence(c)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	points, err := h.svc.EquityCurve(c.Request.Context(), uid, days, minConfidence)
	if err != nil {
		writeServiceError(c, "PaperTrade.EquityCurve", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"days":           days,
		"min_confidence": minConfidence.String(),
		"count":          len(points),
		"points":         points,
	})
}

// parseOptionalConfidence reads the `min_confidence` query
// param. Empty / missing → 0 (no filter). Must parse as a
// float. Service-side clamps to [0, 1] (handler-side clamp
// would 400 — too aggressive for an analyst-driven filter).
func parseOptionalConfidence(c *gin.Context) (decimal.Decimal, error) {
	v := c.Query("min_confidence")
	if v == "" {
		return decimal.Zero, nil
	}
	f, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return decimal.Zero, service.Wrap("min_confidence:non-numeric:"+v, service.ErrBadRequest)
	}
	return decimal.NewFromFloat(f), nil
}
