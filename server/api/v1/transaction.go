package v1

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"

	"alphahunter/middleware"
	"alphahunter/service"
)

// TransactionHandler bundles the position-transaction endpoints.
type TransactionHandler struct {
	svc *service.TransactionService
}

func NewTransactionHandler(svc *service.TransactionService) *TransactionHandler {
	return &TransactionHandler{svc: svc}
}

type recordTransactionReq struct {
	TSCode    string          `json:"ts_code" binding:"required"`
	Action    string          `json:"action" binding:"required"` // "buy" or "sell"
	Shares    int             `json:"shares" binding:"required"`
	Price     decimal.Decimal `json:"price" binding:"required"`
	Fee       decimal.Decimal `json:"fee"`
	TransDate *time.Time      `json:"trans_date"`
	Note      string          `json:"note"`
}

// PostTransaction POST /api/v1/portfolios/:id/transactions — record a buy/sell.
//
// 201 + result（含 new_shares / new_avg_cost / realized_pl per sell）。
func (h *TransactionHandler) PostTransaction(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("trans:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	var req recordTransactionReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("trans:bad-json", service.ErrBadRequest))
		return
	}
	transDate := time.Now()
	if req.TransDate != nil {
		transDate = *req.TransDate
	}
	res, err := h.svc.Record(c.Request.Context(), uid, pid, service.RecordRequest{
		TSCode:    req.TSCode,
		Action:    req.Action,
		Shares:    req.Shares,
		Price:     req.Price,
		Fee:       req.Fee,
		TransDate: transDate,
		Note:      req.Note,
	})
	if err != nil {
		writeServiceError(c, "Transaction.Record", err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

// GetTransactions GET /api/v1/portfolios/:id/transactions — list history.
func (h *TransactionHandler) GetTransactions(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("trans:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	rows, err := h.svc.List(c.Request.Context(), uid, pid)
	if err != nil {
		writeServiceError(c, "Transaction.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}
