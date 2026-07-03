package v1

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/service"
)

// Financial handlers expose the G5 fundamental-data API.
//
// Endpoints:
//
//	GET /api/v1/stocks/:code/financial             — latest snapshot across
//	                                                all 4 financial tables
//	GET /api/v1/stocks/:code/financial/history?limit=20
//	                                              — last N income statements
//
// Errors: 404 when no data for the code (jobs haven't run yet),
// 400 on bad code, 500 on DB error.

// GetFinancialSnapshotHandler serves GET /api/v1/stocks/:code/financial.
func GetFinancialSnapshotHandler(c *gin.Context) {
	svc := mustFinancialSvc(c)
	if svc == nil {
		return
	}
	tsCode := strings.TrimSpace(c.Param("code"))
	snap, err := svc.Snapshot(c.Request.Context(), tsCode)
	if err != nil {
		writeServiceError(c, "GetFinancialSnapshot", err)
		return
	}
	c.JSON(http.StatusOK, snap)
}

// GetFinancialHistoryHandler serves
// GET /api/v1/stocks/:code/financial/history.
func GetFinancialHistoryHandler(c *gin.Context) {
	svc := mustFinancialSvc(c)
	if svc == nil {
		return
	}
	tsCode := strings.TrimSpace(c.Param("code"))
	limit := 20
	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(c, http.StatusBadRequest, errors.New("limit must be positive int"))
			return
		}
		limit = n
	}
	items, err := svc.History(c.Request.Context(), tsCode, limit)
	if err != nil {
		writeServiceError(c, "GetFinancialHistory", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"items":   items,
	})
}

// mustFinancialSvc returns the global FinancialService or writes a
// 503 when it's nil (boot skipped initialization).
func mustFinancialSvc(c *gin.Context) *service.FinancialService {
	if global.AH_FINANCIAL_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("financial service not initialized (check db wiring)"))
		return nil
	}
	return global.AH_FINANCIAL_SVC
}