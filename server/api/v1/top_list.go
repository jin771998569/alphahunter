package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// GetTopListByDateHandler serves GET /v1/top-list?date=YYYY-MM-DD.
//
// Returns the full top_list snapshot for the date — one row per
// (ts_code, trade_date, net_buy_actor) — sorted by ts_code then
// actor for stable rendering. 404 if no rows for the date
// (handler maps service.ErrNotFound); 200 with an empty items
// slice would also be reasonable but the API contract is "404
// when no data, so the UI can render a 'no data for this date'
// state without a separate empty-list check".
func GetTopListByDateHandler(c *gin.Context) {
	svc := mustTopListSvc(c)
	if svc == nil {
		return
	}
	dateStr := c.Query("date")
	if dateStr == "" {
		writeError(c, http.StatusBadRequest, errors.New("date query param required (YYYY-MM-DD)"))
		return
	}
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("date:bad-format:"+dateStr, service.ErrBadRequest))
		return
	}
	rows, err := svc.GetByDate(c.Request.Context(), date)
	if err != nil {
		writeTopListError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"trade_date": date.Format("2006-01-02"),
		"count":      len(rows),
		"items":      rows,
	})
}

// GetTopListByCodeHandler serves GET /v1/top-list/code/:tsCode?days=N.
//
// Returns the most recent N daily snapshots for tsCode, oldest
// first. Default days=30, clamped to [1, 365]. Used by the
// per-stock history strip ("this stock hit the top list on N
// of the last 30 days").
func GetTopListByCodeHandler(c *gin.Context) {
	svc := mustTopListSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	if tsCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("tsCode path param required"))
		return
	}
	days, err := parseOptionalInt(c, "days", 30)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, days)
	if err != nil {
		writeTopListError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

// mustTopListSvc pulls the top_list service singleton off the
// gin context. Returns nil after writing a 503 if the service
// is uninitialized. Mirrors mustForecastSvc / mustMarketSvc.
func mustTopListSvc(c *gin.Context) *service.TopListService {
	if global.AH_TOP_LIST_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("top_list service not initialized"))
		return nil
	}
	return global.AH_TOP_LIST_SVC
}

// writeTopListError maps service sentinels to HTTP status codes.
// Mirrors writeForecastError / writeServiceError so every handler
// in the package returns errors in the same shape.
func writeTopListError(c *gin.Context, err error) {
	switch {
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	default:
		global.AH_LOG.Error("top_list handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// Reference for any future reader: model.TopList is the on-wire
// JSON shape (it has json tags). When the model schema changes,
// re-check the bin JSON columns (none here — top_list has no
// embedded JSON blobs).
var _ = model.TopList{}
