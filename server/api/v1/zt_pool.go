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

// GetZtPoolByDateHandler serves GET /v1/zt-pool?date=YYYY-MM-DD.
//
// Returns the full limit-up pool snapshot for the date —
// one row per (ts_code, trade_date) — sorted by ts_code for
// stable rendering. 404 if no rows for the date.
func GetZtPoolByDateHandler(c *gin.Context) {
	svc := mustZtPoolSvc(c)
	if svc == nil {
		return
	}
	dateStr := c.Query("date")
	if dateStr == "" {
		writeError(c, http.StatusBadRequest, errors.New("date query param required (YYYY-MM-DD)"))
		return
	}
	date, err := time.Parse("2006-01-02", dateStr)
	if err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("date:bad-format:"+dateStr, service.ErrBadRequest))
		return
	}
	rows, err := svc.GetByDate(c.Request.Context(), date)
	if err != nil {
		writeZtPoolError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"trade_date": date.Format("2006-01-02"),
		"count":      len(rows),
		"items":      rows,
	})
}

// GetZtPoolByCodeHandler serves GET /v1/zt-pool/code/:tsCode?days=N.
//
// Returns the most recent N daily snapshots for tsCode, oldest
// first. Default days=30, clamped to [1, 365].
func GetZtPoolByCodeHandler(c *gin.Context) {
	svc := mustZtPoolSvc(c)
	if svc == nil {
		return
	}
	tsCode := c.Param("tsCode")
	if tsCode == "" {
		writeError(c, http.StatusBadRequest, errors.New("tsCode path param required"))
		return
	}
	days, err := parseOptionalInt(c, "days", 30)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	rows, err := svc.GetByCode(c.Request.Context(), tsCode, days)
	if err != nil {
		writeZtPoolError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

func mustZtPoolSvc(c *gin.Context) *service.ZtPoolService {
	if global.AH_ZT_POOL_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("zt_pool service not initialized"))
		return nil
	}
	return global.AH_ZT_POOL_SVC
}

func writeZtPoolError(c *gin.Context, err error) {
	switch {
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	default:
		global.AH_LOG.Error("zt_pool handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

var _ = model.ZtPool{}
