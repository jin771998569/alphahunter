package v1

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// Analysis handlers expose the LLM-driven decision-dashboard API (Phase G10.2).
//
// Endpoints:
//
//	POST /api/v1/analyses                  — kick off an analysis run
//	GET  /api/v1/analyses                  — list recent reports
//	GET  /api/v1/analyses/:id              — fetch one report (incl. dashboard JSON)
//
// Errors follow the market.go convention:
//
//	service.ErrNotFound     → 404
//	service.ErrBadRequest   → 400
//	everything else         → 500
//
// Analyze can take 5-30 seconds (LLM latency). Phase G10.3 will add
// a /async variant + webhook push for the long-poll path.

// CreateAnalysisRequest is the body of POST /analyses.
type CreateAnalysisRequest struct {
	TSCode       string `json:"ts_code"`
	AsOf         string `json:"as_of,omitempty"` // RFC3339; defaults to now
	Provider     string `json:"provider,omitempty"`
	LookbackDays int    `json:"lookback_days,omitempty"`
	NewsLimit    int    `json:"news_limit,omitempty"`
}

// AnalysisResponse wraps one AnalysisReport. Dashboard is decoded into
// model.DecisionDashboard for the convenience of the frontend; raw
// JSON stays in the DB column.
type AnalysisResponse struct {
	model.AnalysisReport
}

// CreateAnalysisHandler serves POST /api/v1/analyses.
func CreateAnalysisHandler(c *gin.Context) {
	svc := mustAnalysisSvc(c)
	if svc == nil {
		return
	}

	var req CreateAnalysisRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid json body: "+err.Error()))
		return
	}
	if req.TSCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("ts_code required"))
		return
	}

	asOf := time.Now()
	if req.AsOf != "" {
		t, err := time.Parse(time.RFC3339, req.AsOf)
		if err != nil {
			writeError(c, http.StatusBadRequest, errors.New("as_of must be RFC3339"))
			return
		}
		asOf = t
	}

	report, err := svc.Analyze(c.Request.Context(), service.AnalyzeRequest{
		TSCode:       req.TSCode,
		AsOf:         asOf,
		Provider:     req.Provider,
		LookbackDays: req.LookbackDays,
		NewsLimit:    req.NewsLimit,
	})
	if err != nil {
		writeServiceError(c, "CreateAnalysis", err)
		return
	}
	c.JSON(http.StatusCreated, AnalysisResponse{*report})
}

// ListAnalysesHandler serves GET /api/v1/analyses.
//
// Query params:
//
//	ts_code  — exact match filter
//	status   — exact match filter
//	limit    — page size, 1..100, default 20
//	offset   — >= 0, default 0
func ListAnalysesHandler(c *gin.Context) {
	svc := mustAnalysisSvc(c)
	if svc == nil {
		return
	}
	limit, offset, err := parseLimitOffset(c, 20, 100)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, total, err := svc.List(c.Request.Context(), service.ListFilter{
		TSCode: c.Query("ts_code"),
		Status: c.Query("status"),
		Limit:  limit,
		Offset: offset,
	})
	if err != nil {
		writeServiceError(c, "ListAnalyses", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items":  rows,
		"total":  total,
		"limit":  limit,
		"offset": offset,
	})
}

// GetAnalysisHandler serves GET /api/v1/analyses/:id.
func GetAnalysisHandler(c *gin.Context) {
	svc := mustAnalysisSvc(c)
	if svc == nil {
		return
	}
	idStr := c.Param("id")
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		writeError(c, http.StatusBadRequest, errors.New("id must be uint"))
		return
	}
	report, err := svc.GetByID(c.Request.Context(), id)
	if err != nil {
		writeServiceError(c, "GetAnalysis", err)
		return
	}
	c.JSON(http.StatusOK, AnalysisResponse{*report})
}

// mustAnalysisSvc returns the global AnalysisService or writes a 500
// when it's nil (boot skipped initialization, e.g., LLM providers all
// disabled).
func mustAnalysisSvc(c *gin.Context) *service.AnalysisService {
	if global.AH_ANALYSIS_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("analysis service not initialized (check llm.providers in config)"))
		return nil
	}
	return global.AH_ANALYSIS_SVC
}