package v1

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"alphahunter/middleware"
	"alphahunter/service"
)

// PositionHandler bundles the position endpoints.
type PositionHandler struct {
	svc *service.PositionService
}

func NewPositionHandler(svc *service.PositionService) *PositionHandler {
	return &PositionHandler{svc: svc}
}

// GetPositions GET /api/v1/portfolios/:id/positions — list with P&L.
func (h *PositionHandler) GetPositions(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("position:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	rows, err := h.svc.List(c.Request.Context(), uid, pid)
	if err != nil {
		writeServiceError(c, "Position.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

// GetPortfolioSummary GET /api/v1/portfolios/:id/summary — aggregate.
func (h *PositionHandler) GetPortfolioSummary(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("position:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	sum, err := h.svc.Summary(c.Request.Context(), uid, pid)
	if err != nil {
		writeServiceError(c, "Position.Summary", err)
		return
	}
	c.JSON(http.StatusOK, sum)
}

type addPositionReq struct {
	TSCode   string          `json:"ts_code" binding:"required"`
	Shares   int             `json:"shares"`
	AvgCost  decimal.Decimal `json:"avg_cost"`
	OpenDate *time.Time      `json:"open_date"`
}

// PostPosition POST /api/v1/portfolios/:id/positions — upsert.
func (h *PositionHandler) PostPosition(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("position:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	var req addPositionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("position:bad-json", service.ErrBadRequest))
		return
	}
	res, err := h.svc.Add(c.Request.Context(), uid, pid, service.AddPositionRequest{
		TSCode:   req.TSCode,
		Shares:   req.Shares,
		AvgCost:  req.AvgCost,
		OpenDate: req.OpenDate,
	})
	if err != nil {
		writeServiceError(c, "Position.Add", err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// DeletePosition DELETE /api/v1/portfolios/:id/positions/:pos_id — remove one.
func (h *PositionHandler) DeletePosition(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("position:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	posID, ok := parseNestedIDParam(c, "pos_id")
	if !ok {
		return
	}
	if err := h.svc.Remove(c.Request.Context(), uid, pid, posID); err != nil {
		writeServiceError(c, "Position.Remove", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// parseNestedIDParam reads :pos_id (or any named) path param.
func parseNestedIDParam(c *gin.Context, name string) (int64, bool) {
	idStr := c.Param(name)
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("bad-"+name, service.ErrBadRequest))
		return 0, false
	}
	return id, true
}
