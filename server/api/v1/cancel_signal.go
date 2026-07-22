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

// GetCancelSignalByCodeHandler serves
// GET /v1/cancel-signal/:tsCode?minutes=N. Returns the recent
// cancel signals for the code (rapid_drop / sudden_clear events
// detected by the G18.3 hot poller). minutes defaults to 60
// (1 hour of history), clamped to [1, 1440] (24h, matches the
// documented retention window).
func GetCancelSignalByCodeHandler(c *gin.Context) {
	svc := mustCancelSignalSvc(c)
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
		writeCancelSignalError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"minutes": minutes,
		"count":   len(rows),
		"items":   rows,
	})
}

func mustCancelSignalSvc(c *gin.Context) *service.CancelSignalService {
	if global.AH_CANCEL_SIGNAL_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("cancel_signal service not initialized"))
		return nil
	}
	return global.AH_CANCEL_SIGNAL_SVC
}

func writeCancelSignalError(c *gin.Context, err error) {
	switch {
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	default:
		global.AH_LOG.Error("cancel_signal handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

var _ = model.CancelSignal{}
