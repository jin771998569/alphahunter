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

// TechAnalysis handlers expose the G11 technical-analysis pipeline as
// a REST API (Phase G11.4). The pipeline itself is a pure function
// (`TechAnalysisService.RunPipeline`); these handlers wrap it with
// parameter validation + JSON marshaling.
//
// Endpoints:
//
//	GET  /api/v1/analysis/:ts_code?days=60  — single-stock full analysis
//	POST /api/v1/analysis/batch             — multi-stock (≤20) batch
//
// Errors follow the market.go convention: ErrNotFound → 404,
// ErrBadRequest → 400, anything else → 500.

// GetTechAnalysisHandler serves GET /api/v1/analysis/:ts_code.
func GetTechAnalysisHandler(c *gin.Context) {
	svc := mustTechSvc(c)
	if svc == nil {
		return
	}
	tsCode := strings.TrimSpace(c.Param("ts_code"))
	if tsCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("ts_code required"))
		return
	}
	days := 60
	if d := c.Query("days"); d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n <= 0 {
			writeError(c, http.StatusBadRequest, errors.New("days must be positive int"))
			return
		}
		days = n
	}
	result, err := svc.Analyze(c.Request.Context(), service.TechAnalyzeRequest{
		TSCode: tsCode,
		Days:   days,
	})
	if err != nil {
		writeServiceError(c, "GetTechAnalysis", err)
		return
	}
	c.JSON(http.StatusOK, result)
}

// BatchTechAnalysisRequest is the body of POST /api/v1/analysis/batch.
type BatchTechAnalysisRequest struct {
	TSCodes []string `json:"ts_codes"`
	Days    int      `json:"days,omitempty"`
}

// BatchTechAnalysisResponse is a slim wrapper so we can attach a
// per-item error without losing the rest of the batch.
type BatchTechAnalysisResponse struct {
	Items   []service.TechAnalysisResult `json:"items"`
	Errors  []BatchError                 `json:"errors,omitempty"`
	Success int                          `json:"success"`
	Failed  int                          `json:"failed"`
}

// BatchError carries one failed item from a batch run.
type BatchError struct {
	TSCode string `json:"ts_code"`
	Error  string `json:"error"`
}

// PostBatchTechAnalysisHandler serves POST /api/v1/analysis/batch.
//
// Failures are isolated per item — one bad ts_code does not abort the
// rest of the batch. Capped at 20 codes to keep response sizes and
// downstream load bounded.
func PostBatchTechAnalysisHandler(c *gin.Context) {
	svc := mustTechSvc(c)
	if svc == nil {
		return
	}
	var req BatchTechAnalysisRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest, errors.New("invalid json body: "+err.Error()))
		return
	}
	if len(req.TSCodes) == 0 {
		writeError(c, http.StatusBadRequest, errors.New("ts_codes required"))
		return
	}
	if len(req.TSCodes) > 20 {
		writeError(c, http.StatusBadRequest, errors.New("ts_codes: too many (max 20)"))
		return
	}
	days := req.Days
	if days <= 0 {
		days = 60
	}
	resp := BatchTechAnalysisResponse{
		Items: make([]service.TechAnalysisResult, 0, len(req.TSCodes)),
	}
	for _, code := range req.TSCodes {
		code = strings.TrimSpace(code)
		if code == "" {
			resp.Errors = append(resp.Errors, BatchError{TSCode: code, Error: "empty ts_code"})
			resp.Failed++
			continue
		}
		result, err := svc.Analyze(c.Request.Context(), service.TechAnalyzeRequest{
			TSCode: code, Days: days,
		})
		if err != nil {
			resp.Errors = append(resp.Errors, BatchError{TSCode: code, Error: err.Error()})
			resp.Failed++
			continue
		}
		resp.Items = append(resp.Items, *result)
		resp.Success++
	}
	c.JSON(http.StatusOK, resp)
}

// mustTechSvc returns the global TechAnalysisService or writes a 503
// when it's nil (boot skipped initialization).
func mustTechSvc(c *gin.Context) *service.TechAnalysisService {
	if global.AH_TECH_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("tech analysis service not initialized (check db + marketSvc wiring)"))
		return nil
	}
	return global.AH_TECH_SVC
}