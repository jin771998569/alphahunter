package v1

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

// Market handlers expose the read-side market data API. All routes
// here delegate to global.AH_MARKET_SVC (built in
// initialize/source_manager.go).
//
// Error mapping convention (uniform across the 7 endpoints):
//
//	service.ErrNotFound     → 404
//	service.ErrBadRequest   → 400
//	service.ErrSourceError  → 502
//	anything else           → 500

// StockListResponse is the payload of GET /api/v1/stocks.
type StockListResponse struct {
	Items  []service.StockSummary `json:"items"`
	Total  int                    `json:"total"`
	Limit  int                    `json:"limit"`
	Offset int                    `json:"offset"`
}

// StockDetailResponse is the payload of GET /api/v1/stocks/:code.
type StockDetailResponse = service.StockDetail

// KlineListResponse is the payload of GET /api/v1/stocks/:code/kline.
type KlineListResponse struct {
	TSCode string             `json:"ts_code"`
	Period string             `json:"period"`
	Start  string             `json:"start,omitempty"`
	End    string             `json:"end,omitempty"`
	Count  int                `json:"count"`
	Items  []service.KlineBar `json:"items"`
}

// QuoteSnapshotResponse is the payload of GET /api/v1/stocks/:code/quote.
type QuoteSnapshotResponse = service.QuoteSnapshot

// QuoteBatchResponse is the payload of GET /api/v1/stocks/quote.
//
// Skipped holds codes that were filtered out before the service
// call (board codes like "BK0481", index codes like "sh.000300",
// empty / whitespace, malformed formats). The dashboard frequently
// mixes stock + index + board codes in one watchlist; failing the
// whole batch because one entry is a board is worse UX than just
// returning quotes for the valid subset and reporting which were
// skipped.
type QuoteBatchResponse struct {
	Items   []service.QuoteSnapshot `json:"items"`
	Skipped []string                `json:"skipped,omitempty"`
	Total   int                     `json:"total"`
}

// IndexListResponse is the payload of GET /api/v1/indices.
type IndexListResponse struct {
	Items []service.IndexBasic `json:"items"`
	Total int                  `json:"total"`
}

// IndustryListResponse is the payload of GET /api/v1/industries.
type IndustryListResponse struct {
	Items []service.Industry `json:"items"`
	Total int                `json:"total"`
}

// ListStocksHandler serves GET /api/v1/stocks.
//
// Query params (all optional):
//
//	market    — exact market code (SH / SZ / BJ); invalid value → 400
//	is_active — 0 or 1; any other value → 400
//	keyword   — fuzzy match on ts_code / symbol / name
//	limit     — page size, 1..500, default 50
//	offset    — page start, >= 0, default 0
func ListStocksHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	limit, offset, err := parseLimitOffset(c, 50, 500)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}

	filter := service.ListStocksFilter{
		Market:  c.Query("market"),
		Keyword: c.Query("keyword"),
		Limit:   limit,
		Offset:  offset,
	}
	if v := c.Query("is_active"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || (n != 0 && n != 1) {
			writeError(c, http.StatusBadRequest,
				service.Wrap("is_active:bad:"+v, service.ErrBadRequest))
			return
		}
		filter.IsActive = &n
	}

	res, err := svc.ListStocks(c.Request.Context(), filter)
	if err != nil {
		writeServiceError(c, "ListStocks", err)
		return
	}
	c.JSON(http.StatusOK, StockListResponse{
		Items:  res.Items,
		Total:  res.Total,
		Limit:  res.Limit,
		Offset: res.Offset,
	})
}

// GetStockHandler serves GET /api/v1/stocks/:code.
func GetStockHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	tsCode := c.Param("code")
	detail, err := svc.GetStock(c.Request.Context(), tsCode)
	if err != nil {
		writeServiceError(c, "GetStock", err)
		return
	}
	c.JSON(http.StatusOK, detail)
}

// GetKlineHandler serves GET /api/v1/stocks/:code/kline.
//
// Query params:
//
//	period  — "daily" (default) or "30m"
//	start   — date "YYYY-MM-DD" (inclusive); daily only
//	end     — date "YYYY-MM-DD" (inclusive); daily only
//
// "daily": DB-first; on DB miss, falls through to upstream and writes
// the result back.
func GetKlineHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	tsCode := c.Param("code")
	period := c.DefaultQuery("period", "daily")

	var start, end time.Time
	if v := c.Query("start"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			writeError(c, http.StatusBadRequest,
				service.Wrap("start:bad:"+v, service.ErrBadRequest))
			return
		}
		start = t
	}
	if v := c.Query("end"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			writeError(c, http.StatusBadRequest,
				service.Wrap("end:bad:"+v, service.ErrBadRequest))
			return
		}
		end = t
	}

	bars, err := svc.GetKline(c.Request.Context(), tsCode, period, start, end)
	if err != nil {
		writeServiceError(c, "GetKline", err)
		return
	}
	resp := KlineListResponse{
		TSCode: tsCode,
		Period: period,
		Count:  len(bars),
		Items:  bars,
	}
	if !start.IsZero() {
		resp.Start = start.Format("2006-01-02")
	}
	if !end.IsZero() {
		resp.End = end.Format("2006-01-02")
	}
	c.JSON(http.StatusOK, resp)
}

// GetQuoteHandler serves GET /api/v1/stocks/:code/quote.
func GetQuoteHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	tsCode := c.Param("code")
	quote, err := svc.GetQuote(c.Request.Context(), tsCode)
	if err != nil {
		writeServiceError(c, "GetQuote", err)
		return
	}
	c.JSON(http.StatusOK, quote)
}

// GetQuotesBatchHandler serves GET /api/v1/stocks/quote?codes=A,B,C.
//
// Query params:
//
//	codes — comma-separated ts_code list; must be ≤ 2000 chars and
//	        contain ≥ 1 entry.
func GetQuotesBatchHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	raw := c.Query("codes")
	if raw == "" {
		writeError(c, http.StatusBadRequest,
			service.Wrap("codes:empty", service.ErrBadRequest))
		return
	}
	if len(raw) > 2000 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("codes:too-long", service.ErrBadRequest))
		return
	}
	parts := strings.Split(raw, ",")
	codes := make([]string, 0, len(parts))
	invalid := make([]string, 0)
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if err := service.ValidateTsCode(p); err != nil {
			// Skip codes that don't match the stock format (e.g.
			// BK0481 board indices, indices like sh.000300). The
			// dashboard routinely mixes board + stock codes; failing
			// the whole batch because one is a board hurts UX. The
			// invalid ones are returned in `skipped` so the frontend
			// can decide what to do (drop a row, log, etc.).
			invalid = append(invalid, p)
			continue
		}
		codes = append(codes, p)
	}
	if len(codes) == 0 && len(invalid) > 0 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("codes:no-valid", service.ErrBadRequest))
		return
	}

	quotes, err := svc.GetQuotesBatch(c.Request.Context(), codes)
	if err != nil {
		writeServiceError(c, "GetQuotesBatch", err)
		return
	}
	c.JSON(http.StatusOK, QuoteBatchResponse{
		Items:   quotes,
		Skipped: invalid,
		Total:   len(quotes),
	})
}

// ListIndicesHandler serves GET /api/v1/indices.
func ListIndicesHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	items, err := svc.ListIndexes(c.Request.Context())
	if err != nil {
		writeServiceError(c, "ListIndices", err)
		return
	}
	c.JSON(http.StatusOK, IndexListResponse{
		Items: items,
		Total: len(items),
	})
}

// ListIndustriesHandler serves GET /api/v1/industries.
func ListIndustriesHandler(c *gin.Context) {
	svc := mustMarketSvc(c)
	if svc == nil {
		return
	}

	items, err := svc.ListIndustries(c.Request.Context())
	if err != nil {
		writeServiceError(c, "ListIndustries", err)
		return
	}
	c.JSON(http.StatusOK, IndustryListResponse{
		Items: items,
		Total: len(items),
	})
}

// mustMarketSvc returns the global MarketService or writes a 500 if
// it's nil.
func mustMarketSvc(c *gin.Context) *service.MarketService {
	if global.AH_MARKET_SVC == nil {
		writeError(c, http.StatusInternalServerError, errors.New("market service not initialized"))
		return nil
	}
	return global.AH_MARKET_SVC
}

// parseLimitOffset pulls limit + offset from the query string with
// defaults and bounds.
func parseLimitOffset(c *gin.Context, defaultLimit, maxLimit int) (int, int, error) {
	limit := defaultLimit
	offset := 0

	if v := c.Query("limit"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, 0, service.Wrap("parseLimit:non-int:"+v, service.ErrBadRequest)
		}
		if n < 1 {
			return 0, 0, service.Wrap("parseLimit:<1", service.ErrBadRequest)
		}
		if n > maxLimit {
			return 0, 0, service.Wrap("parseLimit:>max", service.ErrBadRequest)
		}
		limit = n
	}

	if v := c.Query("offset"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil {
			return 0, 0, service.Wrap("parseOffset:non-int:"+v, service.ErrBadRequest)
		}
		if n < 0 {
			return 0, 0, service.Wrap("parseOffset:<0", service.ErrBadRequest)
		}
		offset = n
	}

	return limit, offset, nil
}

// writeServiceError maps service sentinels to HTTP status codes.
func writeServiceError(c *gin.Context, op string, err error) {
	switch {
	case errors.Is(err, service.ErrNotFound):
		writeError(c, http.StatusNotFound, err)
	case errors.Is(err, service.ErrBadRequest):
		writeError(c, http.StatusBadRequest, err)
	case errors.Is(err, service.ErrSourceError):
		global.AH_LOG.Warn("market handler source error",
			zap.String("op", op),
			zap.Error(err),
		)
		writeError(c, http.StatusBadGateway, err)
	default:
		global.AH_LOG.Error("market handler unexpected error",
			zap.String("op", op),
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// writeError is a tiny helper so every handler returns the same shape.
func writeError(c *gin.Context, code int, err error) {
	c.JSON(code, gin.H{"error": err.Error()})
}