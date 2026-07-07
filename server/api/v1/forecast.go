package v1

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"alphahunter/global"
	"alphahunter/service"
)

// ForecastResponse is the payload of GET /api/v1/forecast/:code.
type ForecastResponse = service.ForecastResult

// ForecastRankResponse is the payload of GET /api/v1/forecast/rank.
type ForecastRankResponse = service.ForecastRankResult

func GetForecastHandler(c *gin.Context) {
	svc := mustForecastSvc(c)
	if svc == nil {
		return
	}
	horizon, err := parseOptionalInt(c, "horizon", 1)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	res, err := svc.Predict(c.Request.Context(), c.Param("code"), horizon)
	if err != nil {
		writeForecastError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func GetForecastRankHandler(c *gin.Context) {
	svc := mustForecastSvc(c)
	if svc == nil {
		return
	}
	horizon, err := parseOptionalInt(c, "horizon", 1)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	limit, err := parseOptionalInt(c, "limit", 20)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	res, err := svc.Rank(c.Request.Context(), horizon, limit, c.Query("model_name"), c.Query("version"))
	if err != nil {
		writeForecastError(c, err)
		return
	}
	c.JSON(http.StatusOK, res)
}

func mustForecastSvc(c *gin.Context) *service.ForecastService {
	if global.AH_FORECAST_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("forecast service not initialized"))
		return nil
	}
	return global.AH_FORECAST_SVC
}

func writeForecastError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrBadRequest):
		writeError(c, http.StatusBadRequest, err)
	case errors.Is(err, service.ErrNotFound):
		writeError(c, http.StatusNotFound, err)
	case errors.Is(err, service.ErrSourceError):
		writeError(c, http.StatusBadGateway, err)
	default:
		writeError(c, http.StatusInternalServerError, err)
	}
}

func parseOptionalInt(c *gin.Context, key string, fallback int) (int, error) {
	v := c.Query(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, service.Wrap(key+":non-int:"+v, service.ErrBadRequest)
	}
	return n, nil
}
