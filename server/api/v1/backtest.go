package v1

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/service"
)

// Backtest handlers expose the G12 backtesting engine as a REST API
// (Phase G12.3 + G13.1 async path).
//
// Endpoints:
//
//	GET  /api/v1/backtest/strategies           — list available strategies
//	POST /api/v1/backtest/run                  — synchronous backtest
//	POST /api/v1/backtest/async-run            — enqueue an async backtest (G13.1)
//	GET  /api/v1/backtest/runs                 — list recent runs
//	GET  /api/v1/backtest/runs/:id             — fetch one run + trades (poll for async status)
//
// Errors follow the convention used by other handlers (market.go /
// analysis.go): service.ErrNotFound → 404, ErrBadRequest → 400,
// anything else → 500.

// RunBacktestRequest is the body of POST /backtest/run.
type RunBacktestRequest struct {
	TSCode          string  `json:"ts_code"`
	Strategy        string  `json:"strategy"`
	StartDate       string  `json:"start_date"`        // YYYY-MM-DD
	EndDate         string  `json:"end_date"`          // YYYY-MM-DD
	InitialCash     float64 `json:"initial_cash"`
	AllowFractional *bool   `json:"allow_fractional,omitempty"`
	CommissionRate  float64 `json:"commission_rate,omitempty"`
}

// RunBacktestHandler serves POST /api/v1/backtest/run.
func RunBacktestHandler(c *gin.Context) {
	svc := mustBacktestSvc(c)
	if svc == nil {
		return
	}
	var req RunBacktestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid json body: "+err.Error()))
		return
	}
	if req.TSCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("ts_code required"))
		return
	}
	if req.Strategy == "" {
		writeError(c, http.StatusBadRequest, errors.New("strategy required"))
		return
	}
	if req.InitialCash <= 0 {
		req.InitialCash = 100000
	}
	start, err := time.Parse("2006-01-02", req.StartDate)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("start_date must be YYYY-MM-DD"))
		return
	}
	end, err := time.Parse("2006-01-02", req.EndDate)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("end_date must be YYYY-MM-DD"))
		return
	}
	result, err := svc.Run(c.Request.Context(), service.RunRequest{
		TSCode:          req.TSCode,
		Strategy:        req.Strategy,
		StartDate:       start,
		EndDate:         end,
		InitialCash:     req.InitialCash,
		AllowFractional: req.AllowFractional,
		CommissionRate:  req.CommissionRate,
	})
	if err != nil {
		writeServiceError(c, "RunBacktest", err)
		return
	}
	c.JSON(http.StatusCreated, result)
}

// ListBacktestStrategiesHandler serves GET /api/v1/backtest/strategies.
func ListBacktestStrategiesHandler(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"items": service.AvailableStrategies(),
	})
}

// ListBacktestRunsHandler serves GET /api/v1/backtest/runs.
//
// Query params:
//
//	ts_code  — exact match filter
//	strategy — exact match filter
//	limit    — 1..100, default 20
//	offset   — >= 0, default 0
func ListBacktestRunsHandler(c *gin.Context) {
	svc := mustBacktestSvc(c)
	if svc == nil {
		return
	}
	limit, offset, err := parseLimitOffset(c, 20, 100)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, total, err := svc.List(c.Request.Context(), service.BacktestListFilter{
		TSCode:   c.Query("ts_code"),
		Strategy: c.Query("strategy"),
		Limit:    limit,
		Offset:   offset,
	})
	if err != nil {
		writeServiceError(c, "ListBacktestRuns", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":  rows,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// GetBacktestRunHandler serves GET /api/v1/backtest/runs/:id.
func GetBacktestRunHandler(c *gin.Context) {
	svc := mustBacktestSvc(c)
	if svc == nil {
		return
	}
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("id must be uint"))
		return
	}
	run, trades, err := svc.GetByID(c.Request.Context(), id)
	if err != nil {
		writeServiceError(c, "GetBacktestRun", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"run":    run,
		"trades": trades,
	})
}

// mustBacktestSvc returns the global BacktestService or writes a 503
// when it's nil (boot skipped initialization).
func mustBacktestSvc(c *gin.Context) *service.BacktestService {
	if global.AH_BACKTEST_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("backtest service not initialized (check db + marketSvc wiring)"))
		return nil
	}
	return global.AH_BACKTEST_SVC
}

// RunAsyncBacktestHandler serves POST /api/v1/backtest/async-run
// (Phase G13.1).
//
// Body shape matches RunBacktestRequest exactly so callers can
// flip between sync and async with the same payload. The handler
// inserts a "pending" row synchronously, returns 202 Accepted with
// the row id, and a worker goroutine picks up the actual backtest.
// Clients poll GET /api/v1/backtest/runs/:id until the row's
// status leaves "pending".
//
// Cheap synchronous validations (TSCode, Strategy, date range)
// surface as 400 here so callers get immediate feedback. Anything
// that requires hitting the market service — kline fetch, engine
// execution, persist — runs in the worker and surfaces later as
// status="failed" + error_message on the row.
//
// Response shape:
//
//	{ "id": <uint64>, "status": "pending" }
//
// Clients should treat the returned `id` as opaque and use it as
// the :id parameter on GET /backtest/runs/:id for status polling.
func RunAsyncBacktestHandler(c *gin.Context) {
	svc := mustBacktestSvc(c)
	if svc == nil {
		return
	}
	var req RunBacktestRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid json body: "+err.Error()))
		return
	}
	if req.TSCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("ts_code required"))
		return
	}
	if req.Strategy == "" {
		writeError(c, http.StatusBadRequest, errors.New("strategy required"))
		return
	}
	if req.InitialCash <= 0 {
		req.InitialCash = 100000
	}
	start, err := time.Parse("2006-01-02", req.StartDate)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("start_date must be YYYY-MM-DD"))
		return
	}
	end, err := time.Parse("2006-01-02", req.EndDate)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("end_date must be YYYY-MM-DD"))
		return
	}
	row, err := svc.RunAsync(c.Request.Context(), service.RunRequest{
		TSCode:          req.TSCode,
		Strategy:        req.Strategy,
		StartDate:       start,
		EndDate:         end,
		InitialCash:     req.InitialCash,
		AllowFractional: req.AllowFractional,
		CommissionRate:  req.CommissionRate,
	})
	if err != nil {
		writeServiceError(c, "RunAsyncBacktest", err)
		return
	}
	c.JSON(http.StatusAccepted, gin.H{
		"id":     row.ID,
		"status": row.Status,
	})
}