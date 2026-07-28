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

// PeriodToBucketMinutes maps the G18.10/11c 盘口 period
// radio token to the bucket width in minutes. Default (and
// the value when ?period= is missing or invalid) is 5m —
// matches the prior hard-coded cancel-signal window so
// existing 存量 users see no change on first load.
//
// The frontend will pass these tokens in the order they
// appear on the radio; the table here is the same as the
// G18.11c StockDetailView.cancelSignalMinutes computed
// so the bucket width matches the cancel-signal bar chart
// (1m/5m/15m radio → 1/5/15 min bucket).
var periodToBucketMinutes = map[string]int{
	"1m":  1,
	"5m":  5,
	"15m": 15,
}

// periodToWindowMinutes maps the period radio to the
// fetch window in minutes. Wider windows for longer
// periods so the bar count stays in the 8-30 range —
// same as the G18.11c cancelSignalMinutes table.
//
//   1m  → 30min window, 1min bucket   = 30 bars
//   5m  → 60min window, 5min bucket   = 12 bars (default)
//   15m → 120min window, 15min bucket  = 8 bars
var periodToWindowMinutes = map[string]int{
	"1m":  30,
	"5m":  60,
	"15m": 120,
}

// GetDepthAggregateByCodeHandler serves
// GET /v1/depth/:tsCode/aggregate?period=5m for the G18.x.b
// frontend "volume profile over time" panel (G18.x.a
// follow-up). period defaults to "5m", the same default
// the cancel-signal bar chart uses (G18.11c).
//
// Returns bucketed per-period buy/sell volume + amount
// totals + snapshot count. The G18.x.b frontend renders
// bid/ask volume as a stacked bar chart with one bar per
// bucket — so the operator can see "did the bid stack
// grow or shrink over the last 60 minutes".
//
// 404 when no snapshots exist in the window (the poller
// hasn't ticked for this code yet, or hot tier is off
// — same semantics as the existing depth/history 404).
// 503 when the service isn't wired.
func GetDepthAggregateByCodeHandler(c *gin.Context) {
	svc := mustDepthSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	period := c.DefaultQuery("period", "5m")
	bucketMin, ok := periodToBucketMinutes[period]
	if !ok {
		// Unknown period → 400 (matches the cancel-signal
		// period semantics: the radio sends a known token;
		// a typo from a curl/Postman user is a real error
		// worth surfacing).
		writeError(c, http.StatusBadRequest,
			errors.New("period must be one of: 1m, 5m, 15m"))
		return
	}
	windowMin := periodToWindowMinutes[period]
	buckets, err := svc.Aggregate(c.Request.Context(), tsCode, bucketMin, windowMin)
	if err != nil {
		writeDepthError(c, err)
		return
	}
	if len(buckets) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no depth snapshots for code in window"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"period":  period,
		"minutes": windowMin,
		"count":   len(buckets),
		"items":   buckets,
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
