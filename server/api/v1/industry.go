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

// Industry handlers expose the G5 industry-classification API.
//
// Endpoints:
//
//	GET /api/v1/industries?level=2                  — list industries
//	GET /api/v1/industry/:code/stocks?limit=50     — stocks in industry
//
// Listing and inverse-lookup (stocks in industry) are the two
// dashboard needs. Errors: 400 on bad input, 500 on DB error.

// ListIndustriesWithLevelHandler serves GET /api/v1/industries with
// optional ?level=N filter. Distinct name from the G4
// ListIndustriesHandler in market.go (which is the canonical
// no-filter version) so both handlers can coexist while we
// migrate callers.
func ListIndustriesWithLevelHandler(c *gin.Context) {
	svc := mustIndustrySvc(c)
	if svc == nil {
		return
	}
	level := 0
	if v := c.Query("level"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeError(c, http.StatusBadRequest, errors.New("level must be non-negative int"))
			return
		}
		level = n
	}
	rows, err := svc.List(c.Request.Context(), level)
	if err != nil {
		writeServiceError(c, "ListIndustries", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"items": rows,
		"total": len(rows),
	})
}

// ListIndustryStocksHandler serves GET /api/v1/industry/:code/stocks.
func ListIndustryStocksHandler(c *gin.Context) {
	svc := mustIndustrySvc(c)
	if svc == nil {
		return
	}
	code := strings.TrimSpace(c.Param("code"))
	limit := 50
	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeError(c, http.StatusBadRequest, errors.New("limit must be positive int"))
			return
		}
		limit = n
	}
	items, err := svc.StocksByIndustry(c.Request.Context(), code, limit)
	if err != nil {
		writeServiceError(c, "ListIndustryStocks", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"industry": code,
		"items":    items,
	})
}

// mustIndustrySvc returns the global IndustryService or writes a 503
// when it's nil (boot skipped initialization).
func mustIndustrySvc(c *gin.Context) *service.IndustryService {
	if global.AH_INDUSTRY_SVC == nil {
		writeError(c, http.StatusServiceUnavailable,
			errors.New("industry service not initialized (check db wiring)"))
		return nil
	}
	return global.AH_INDUSTRY_SVC
}