package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// GetLargeOrderByCodeHandler serves GET /v1/large-order/:tsCode
// with optional ?minutes=N (default 1440 = 1 day of data, since
// the upstream is daily-aggregated). Returns the most recent N
// days of large-order rows for the code.
//
// minutes=1440 (default) is "today only" for the common case.
// minutes up to 30*24*60 = 43200 (30 days) is supported, which
// covers the documented 30-day retention window. For per-fill
// granularity, the G18.x follow-up will add a separate endpoint
// backed by a per-fill source (the G18.1 fund-flow endpoint is
// daily-only; per-fill needs a 资金明细 upstream).
func GetLargeOrderByCodeHandler(c *gin.Context) {
	svc := mustLargeOrderSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	minutes, err := parseOptionalInt(c, "minutes", 1440) // default 1 day
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if minutes < 1 {
		minutes = 1
	}
	// Cap at 30 days (60 * 24 * 30 = 43200 minutes) — covers
	// the documented 30-day retention window.
	if minutes > 30*24*60 {
		minutes = 30 * 24 * 60
	}
	// Convert minutes → days for the service-layer query
	// (large_order is daily-aggregated). Round up so a
	// 1-minute query still gets today's data.
	days := (minutes + 24*60 - 1) / (24 * 60)
	if days < 1 {
		days = 1
	}
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, int(days))
	if err != nil {
		writeLargeOrderError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

func mustLargeOrderSvc(c *gin.Context) *service.LargeOrderService {
	if global.AH_LARGE_ORDER_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("large_order service not initialized"))
		return nil
	}
	return global.AH_LARGE_ORDER_SVC
}

func writeLargeOrderError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("large_order handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

var _ = model.LargeOrder{}
