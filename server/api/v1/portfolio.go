package v1

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"alphahunter/middleware"
	"alphahunter/service"
)

// PortfolioHandler bundles portfolio endpoints.
type PortfolioHandler struct {
	svc *service.PortfolioService
}

func NewPortfolioHandler(svc *service.PortfolioService) *PortfolioHandler {
	return &PortfolioHandler{svc: svc}
}

// GetPortfolios GET /api/v1/portfolios — list current user's portfolios.
func (h *PortfolioHandler) GetPortfolios(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("portfolio:no-user", service.ErrUnauthorized))
		return
	}
	rows, err := h.svc.List(c.Request.Context(), uid)
	if err != nil {
		writeServiceError(c, "Portfolio.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

type createPortfolioReq struct {
	Name        string          `json:"name" binding:"required"`
	InitialCash decimal.Decimal `json:"initial_cash"`
}

// PostPortfolio POST /api/v1/portfolios — create one.
//
// 201 + portfolio; 400 if name empty / initial_cash negative.
func (h *PortfolioHandler) PostPortfolio(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("portfolio:no-user", service.ErrUnauthorized))
		return
	}
	var req createPortfolioReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("portfolio:bad-json", service.ErrBadRequest))
		return
	}
	res, err := h.svc.Create(c.Request.Context(), uid, service.CreateRequest{
		Name:        req.Name,
		InitialCash: req.InitialCash,
	})
	if err != nil {
		writeServiceError(c, "Portfolio.Create", err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// GetPortfolio GET /api/v1/portfolios/:id — get one.
func (h *PortfolioHandler) GetPortfolio(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("portfolio:no-user", service.ErrUnauthorized))
		return
	}
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	p, err := h.svc.Get(c.Request.Context(), uid, id)
	if err != nil {
		writeServiceError(c, "Portfolio.Get", err)
		return
	}
	c.JSON(http.StatusOK, p)
}

type updatePortfolioReq struct {
	Name        string          `json:"name" binding:"required"`
	InitialCash decimal.Decimal `json:"initial_cash"`
}

// PatchPortfolio PATCH /api/v1/portfolios/:id — update name / initial_cash.
func (h *PortfolioHandler) PatchPortfolio(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("portfolio:no-user", service.ErrUnauthorized))
		return
	}
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	var req updatePortfolioReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("portfolio:bad-json", service.ErrBadRequest))
		return
	}
	if err := h.svc.Update(c.Request.Context(), uid, id, service.UpdateRequest{
		Name:        req.Name,
		InitialCash: req.InitialCash,
	}); err != nil {
		writeServiceError(c, "Portfolio.Update", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// DeletePortfolio DELETE /api/v1/portfolios/:id — remove one.
//
// 注意：当前不 cascade position。owner 在删之前应先手动清空持仓，
// 或在后续 G7.4 加\"先删 position 再删 portfolio\"的服务端 cascade。
func (h *PortfolioHandler) DeletePortfolio(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("portfolio:no-user", service.ErrUnauthorized))
		return
	}
	id, ok := parseIDParam(c)
	if !ok {
		return
	}
	if err := h.svc.Delete(c.Request.Context(), uid, id); err != nil {
		writeServiceError(c, "Portfolio.Delete", err)
		return
	}
	c.Status(http.StatusNoContent)
}

// parseIDParam parses :id path param into int64. On error, writes
// 400 + false to the response and returns ok=false.
func parseIDParam(c *gin.Context) (int64, bool) {
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("bad-id", service.ErrBadRequest))
		return 0, false
	}
	return id, true
}
