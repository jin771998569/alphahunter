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

// GetDepthByCodeHandler serves GET /v1/depth/:tsCode. Returns
// the most recent depth snapshot — 20 rows (2 side × 10 level)
// for the latest snapshot_time. 404 when no snapshot exists
// for the code (e.g. the poller hasn't ticked for this code
// yet). 503 when the service isn't wired.
func GetDepthByCodeHandler(c *gin.Context) {
	svc := mustDepthSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	rows, err := svc.GetLatest(c.Request.Context(), tsCode)
	if err != nil {
		writeDepthError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code":       tsCode,
		"snapshot_time": rows[0].SnapshotTime,
		"count":         len(rows),
		"items":         rows,
	})
}

// GetDepthHistoryHandler serves GET /v1/depth/:tsCode/history?minutes=N
// for the G18.5 frontend history chart. minutes defaults to 30
// (last 30 minutes of snapshots), clamped to [1, 1440] (24h).
// Returns rows in chronological order (oldest first).
func GetDepthHistoryHandler(c *gin.Context) {
	svc := mustDepthSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	minutes, err := parseOptionalInt(c, "minutes", 30)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	if minutes < 1 {
		minutes = 1
	}
	if minutes > 1440 {
		minutes = 1440
	}
	since := time.Now().Add(-time.Duration(minutes) * time.Minute)
	rows, err := svc.GetHistory(c.Request.Context(), tsCode, since)
	if err != nil {
		writeDepthError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"minutes": minutes,
		"count":   len(rows),
		"items":   rows,
	})
}

// mustDepthSvc pulls the depth service singleton off the
// gin context. Mirrors the mustChipSvc / mustTopListSvc
// pattern from G16.2 / G17.4.
func mustDepthSvc(c *gin.Context) *service.DepthService {
	if global.AH_DEPTH_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("depth service not initialized"))
		return nil
	}
	return global.AH_DEPTH_SVC
}

// writeDepthError maps service sentinels to HTTP status codes.
// Mirrors the chip / top_list / zt_pool error mappers.
func writeDepthError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("depth handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// Reference for any future reader: model.DepthSnapshot is the
// on-wire JSON shape (it has json tags). All decimals are
// string-encoded via shopspring/decimal's MarshalJSON; the
// frontend decodes via the toNum() helper in api/top_list.ts
// (same convention as G17.5).
var _ = model.DepthSnapshot{}
