package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/service"
)

func GetScreenRunsHandler(c *gin.Context) {
	date, err := parseDateQuery(c, "date", startOfTodayUTC())
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	svc := mustScreenSvc(c)
	if svc == nil {
		return
	}
	rows, err := svc.ListRuns(c.Request.Context(), date)
	if err != nil {
		writeScreenError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"date": date.Format("2006-01-02"), "count": len(rows), "items": rows})
}

func GetScreenRunHandler(c *gin.Context) {
	svc := mustScreenSvc(c)
	if svc == nil {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		writeError(c, http.StatusBadRequest, errors.New("id must be a positive integer"))
		return
	}
	row, err := svc.GetRun(c.Request.Context(), id)
	if err != nil {
		writeScreenError(c, err)
		return
	}
	c.JSON(http.StatusOK, row)
}

func GetScreenIndustriesHandler(c *gin.Context) {
	date, err := parseDateQuery(c, "date", startOfTodayUTC())
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	svc := mustScreenSvc(c)
	if svc == nil {
		return
	}
	rows, err := svc.ListIndustries(c.Request.Context(), date)
	if err != nil {
		writeScreenError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"date": date.Format("2006-01-02"), "count": len(rows), "items": rows})
}

func GetScreenResultsHandler(c *gin.Context) {
	svc := mustScreenSvc(c)
	if svc == nil {
		return
	}
	runID, err := strconv.ParseUint(c.Query("run_id"), 10, 64)
	if err != nil || runID == 0 {
		writeError(c, http.StatusBadRequest, errors.New("run_id must be a positive integer"))
		return
	}
	rows, err := svc.ListResults(c.Request.Context(), runID)
	if err != nil {
		writeScreenError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"run_id": runID, "count": len(rows), "items": rows})
}

func mustScreenSvc(c *gin.Context) *service.ScreenService {
	if global.AH_SCREEN_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("screen service not initialized"))
		return nil
	}
	return global.AH_SCREEN_SVC
}

func writeScreenError(c *gin.Context, err error) {
	if service.IsNotFound(err) {
		writeError(c, http.StatusNotFound, err)
		return
	}
	global.AH_LOG.Error("screen handler unexpected error", zap.Error(err))
	writeError(c, http.StatusInternalServerError, err)
}
