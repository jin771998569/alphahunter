package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/middleware"
	"alphahunter/service"
)

// GetOrderBookImbalanceByCodeHandler serves
// GET /v1/orderbook-imbalance/:tsCode?minutes=N. Returns
// the recent imbalance events for the code
// (imbalance_buy_extreme / imbalance_sell_extreme rows
// written by the G18.10 extra_signals_sync cron).
// minutes defaults to 60 (1 hour of history), clamped
// to [1, 1440] (24h, matches the documented retention
// window for the orderbook_imbalance table).
func GetOrderBookImbalanceByCodeHandler(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("imbalance:no-user", service.ErrUnauthorized))
		return
	}
	svc := mustImbalanceSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	minutes, err := parseOptionalInt(c, "minutes", 60)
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
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, since)
	if err != nil {
		writeImbalanceError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no imbalance signals for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"minutes": minutes,
		"count":   len(rows),
		"items":   rows,
	})
}

// GetSpreadSignalByCodeHandler serves
// GET /v1/spread-signal/:tsCode?minutes=N. Returns the
// recent spread-widening events for the code. minutes
// defaults to 60, clamped to [1, 1440].
func GetSpreadSignalByCodeHandler(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("spread:no-user", service.ErrUnauthorized))
		return
	}
	svc := mustSpreadSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	minutes, err := parseOptionalInt(c, "minutes", 60)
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
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, since)
	if err != nil {
		writeSpreadError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no spread signals for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"minutes": minutes,
		"count":   len(rows),
		"items":   rows,
	})
}

// GetBookLockSignalByCodeHandler serves
// GET /v1/book-lock/:tsCode?minutes=N. Returns the
// recent book-lock events (G18.10 cleanup) for the code.
// G18.10a spread.Compute silently returned below_threshold
// when bid >= ask; this endpoint makes those events
// first-class so the operator can see "this code was
// crossed/locked N times in the last hour" (a strong
// liquidity signal). minutes defaults to 60, clamped to
// [1, 1440].
func GetBookLockSignalByCodeHandler(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("book-lock:no-user", service.ErrUnauthorized))
		return
	}
	svc := mustBookLockSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	minutes, err := parseOptionalInt(c, "minutes", 60)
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
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, since)
	if err != nil {
		writeBookLockError(c, err)
		return
	}
	if len(rows) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no book-lock signals for code"))
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"minutes": minutes,
		"count":   len(rows),
		"items":   rows,
	})
}

// mustImbalanceSvc returns the global imbalance service
// or writes a 503 and returns nil. Same nil-handling
// pattern as the G18.0/G18.4 handlers — when the
// service is nil (db unavailable at boot), the route
// is short-circuited cleanly rather than panicking.
func mustImbalanceSvc(c *gin.Context) *service.OrderBookImbalanceService {
	if global.AH_IMBALANCE_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("imbalance service not initialized"))
		return nil
	}
	return global.AH_IMBALANCE_SVC
}

func mustSpreadSvc(c *gin.Context) *service.SpreadSignalService {
	if global.AH_SPREAD_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("spread signal service not initialized"))
		return nil
	}
	return global.AH_SPREAD_SVC
}

func writeImbalanceError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("imbalance handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

func writeSpreadError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("spread handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// mustBookLockSvc returns the global book-lock service
// or writes a 503 and returns nil. Same nil-handling
// pattern as mustImbalanceSvc / mustSpreadSvc — when
// the service is nil (db unavailable at boot), the
// route short-circuits cleanly rather than panicking.
func mustBookLockSvc(c *gin.Context) *service.BookLockSignalService {
	if global.AH_BOOK_LOCK_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("book-lock service not initialized"))
		return nil
	}
	return global.AH_BOOK_LOCK_SVC
}

func writeBookLockError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("book-lock handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}
