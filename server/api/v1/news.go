package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// GetNewsByDateHandler serves
// GET /v1/news?date=YYYY-MM-DD&days=N. Returns news in the
// N-day window ENDING on the date (inclusive), newest first.
// date defaults to today (server's UTC date); days defaults
// to 1（旧的单日语义），clamped to [1, 30] — G24.9 前端默认 7。
// 404 → no news for the window (UI renders "no news yet").
func GetNewsByDateHandler(c *gin.Context) {
	svc := mustNewsSvc(c)
	if svc == nil {
		return
	}
	asOf, err := parseDateQuery(c, "date", startOfTodayUTC())
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	days, err := parseOptionalInt(c, "days", 1)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	// clamp 在 handler 做（service 内也有兜底），响应回显的值才真实
	if days < 1 {
		days = 1
	}
	if days > 30 {
		days = 30
	}
	rows, err := svc.GetByDate(c.Request.Context(), asOf, days)
	if err != nil {
		writeNewsError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no news rows for the window"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"date":  asOf.Format("2006-01-02"),
		"days":  days,
		"count": len(rows),
		"items": rows,
	})
}

// GetNewsByCodeHandler serves
// GET /v1/news/code/:tsCode?days=N. Returns news for the
// code in the last N days, newest first. days defaults
// to 7, clamped to [1, 365]. 404 → no news yet (UI
// shows empty state with a "trigger sync" hint).
func GetNewsByCodeHandler(c *gin.Context) {
	svc := mustNewsSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	days, err := parseOptionalInt(c, "days", 7)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, days)
	if err != nil {
		writeNewsError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no news rows for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

// GetNewsLatestByCodeHandler serves
// GET /v1/news/code/:tsCode/latest?limit=N. Returns the
// most recent N news items for the code. limit defaults
// to 10, clamped to [1, 50]. Used by the G21.3 StockDetail
// news tab.
func GetNewsLatestByCodeHandler(c *gin.Context) {
	svc := mustNewsSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	limit, err := parseOptionalInt(c, "limit", 10)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetLatestByCode(c.Request.Context(), tsCode, limit)
	if err != nil {
		writeNewsError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no news rows for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"limit":   limit,
		"count":   len(rows),
		"items":   rows,
	})
}

// mustNewsSvc returns the global NewsService or 503s.
// The service can be nil if the DB didn't wire at boot
// — in that case every endpoint 503s cleanly instead of
// panicking. Same pattern as the G18.2 / G19.1 handlers.
func mustNewsSvc(c *gin.Context) *service.NewsService {
	if global.AH_NEWS_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("news service not initialized"))
		return nil
	}
	return global.AH_NEWS_SVC
}

// writeNewsError maps service-typed errors to HTTP
// responses. Same 400/404/500 mapping as the other
// G17/G18/G19 handlers.
func writeNewsError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("news handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}
