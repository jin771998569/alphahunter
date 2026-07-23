package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// GetAIPickByDateHandler serves
// GET /v1/ai-pick?date=YYYY-MM-DD. Returns every LLM pick
// generated for that trade date, oldest ts_code first. Date
// defaults to today (server's local time). 404 → no picks
// for the date (not an error — the UI renders "no picks
// yet" instead of an error toast).
func GetAIPickByDateHandler(c *gin.Context) {
	svc := mustAIPickSvc(c)
	if svc == nil {
		return
	}
	asOf, err := parseDateQuery(c, "date", startOfTodayUTC())
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetByDate(c.Request.Context(), asOf)
	if err != nil {
		writeAIPickError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no ai_pick rows for date"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"date":  asOf.Format("2006-01-02"),
		"count": len(rows),
		"items": rows,
	})
}

// GetAIPickByCodeHandler serves
// GET /v1/ai-pick/code/:tsCode?days=N. Returns LLM picks
// for tsCode within the last `days` trading days. days
// defaults to 30, clamped to [1, 365]. 404 → no picks yet
// for this code (treat as "no signal" — UI shows the empty
// state).
func GetAIPickByCodeHandler(c *gin.Context) {
	svc := mustAIPickSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	days, err := parseOptionalInt(c, "days", 30)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, days)
	if err != nil {
		writeAIPickError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no ai_pick rows for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

// GetAIPickLatestByCodeHandler serves
// GET /v1/ai-pick/code/:tsCode/latest. Returns the single
// most recent pick for tsCode. Used by the StockDetail panel
// to show a "latest AI verdict" pill (G19.5 frontend).
func GetAIPickLatestByCodeHandler(c *gin.Context) {
	svc := mustAIPickSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	row, err := svc.GetLatestByCode(c.Request.Context(), tsCode)
	if err != nil {
		writeAIPickError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

// PostAIPickGenerateHandler serves
// POST /v1/ai-pick/generate. Body: {"ts_code": "600519.SH",
// "as_of": "YYYY-MM-DD"}. Calls the LLM via the service,
// persists the result, returns the new row. The "as_of"
// field defaults to today if omitted. Intended for manual
// trigger (admin UI button) — bulk daily picks are done by
// the G19.3 cron job.
func PostAIPickGenerateHandler(c *gin.Context) {
	svc := mustAIPickSvc(c)
	if svc == nil {
		return
	}
	var req struct {
		TSCode string `json:"ts_code"`
		AsOf   string `json:"as_of"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	asOf := startOfTodayUTC()
	if req.AsOf != "" {
		parsed, perr := time.Parse("2006-01-02", req.AsOf)
		if perr != nil {
			writeError(c, http.StatusBadRequest, errors.New("as_of must be YYYY-MM-DD"))
			return
		}
		// Normalize the parsed date to UTC 00:00 to match
		// the service's storage format.
		asOf = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, time.UTC)
	}
	row, err := svc.GeneratePick(c.Request.Context(), service.PickInput{
		TSCode: req.TSCode,
		AsOf:   asOf,
	})
	if err != nil {
		writeAIPickError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

// mustAIPickSvc returns the global AIPickService or 503s.
// The service can be nil if either DB or LLM manager failed
// to wire at boot — in that case every endpoint 503s cleanly
// instead of panicking.
func mustAIPickSvc(c *gin.Context) *service.AIPickService {
	if global.AH_AI_PICK_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("ai_pick service not initialized"))
		return nil
	}
	return global.AH_AI_PICK_SVC
}

// writeAIPickError maps service-typed errors to HTTP
// responses. Same 400/404/500 mapping as the other G17/G18
// handlers.
func writeAIPickError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("ai_pick handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// startOfTodayUTC returns today's date at 00:00 in UTC. Used
// as the default for the "date" / "as_of" query/body params.
// The service normalizes all stored PickDate values to UTC
// 00:00 (see AIPickService.GeneratePick for the rationale),
// so the handler must also default to UTC for the default-
// param path to match a query from a CST-fronted client.
func startOfTodayUTC() time.Time {
	now := time.Now().UTC()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
}

// parseDateQuery reads an optional YYYY-MM-DD query param.
// If the param is missing or empty, returns fallback. If
// the param is present but malformed, returns ErrBadRequest.
func parseDateQuery(c *gin.Context, key string, fallback time.Time) (time.Time, error) {
	v := c.Query(key)
	if v == "" {
		return fallback, nil
	}
	t, err := time.Parse("2006-01-02", v)
	if err != nil {
		return time.Time{}, errors.New(key + " must be YYYY-MM-DD")
	}
	return t, nil
}
