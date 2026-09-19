package v1

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// GetTopListByDateHandler serves GET /v1/top-list?date=YYYY-MM-DD[&fallback=1].
//
// Returns the full top_list snapshot for the date — one row per
// (ts_code, trade_date, net_buy_actor) — sorted by ts_code then
// actor for stable rendering. 404 if no rows for the date
// (handler maps service.ErrNotFound); 200 with an empty items
// slice would also be reasonable but the API contract is "404
// when no data, so the UI can render a 'no data for this date'
// state without a separate empty-list check".
//
// G25.2: fallback=1 时，date 无数据则往回找最近有数据的交易日
// （最多 10 天，覆盖周末 + 长假），响应的 trade_date 回传实际
// 数据日期，前端据此替换展示日期。周日 → 周五。
func GetTopListByDateHandler(c *gin.Context) {
	svc := mustTopListSvc(c)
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
	actual := date
	fallback := false
	var rows []model.TopList
	if c.Query("fallback") == "1" {
		actual, rows, err = svc.GetLatestWithFallback(c.Request.Context(), date, 10)
		if err != nil {
			writeTopListError(c, err)
			return
		}
		fallback = !actual.Equal(date)
	} else {
		rows, err = svc.GetByDate(c.Request.Context(), date)
		if err != nil {
			writeTopListError(c, err)
			return
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"trade_date": actual.Format("2006-01-02"),
		"requested_date": date.Format("2006-01-02"),
		"fallback":   fallback,
		"count":      len(rows),
		"items":      rows,
	})
}

// GetTopListWeeklyHandler serves
// GET /v1/top-list/weekly?week=YYYY-MM-DD.
//
// G25.2 周汇总: aggregates the calendar week (Mon..Sun) containing
// `week` — one item per ts_code with 上榜天数 / 买入 / 卖出 / 净额 /
// 总成交额合计 + 最近收盘与上榜原因去重列表, sorted by 净额 desc.
// week defaults to today. 404 → the week has no rows.
func GetTopListWeeklyHandler(c *gin.Context) {
	svc := mustTopListSvc(c)
	if svc == nil {
		return
	}
	var day time.Time
	if w := c.Query("week"); w != "" {
		parsed, err := time.Parse("2006-01-02", w)
		if err != nil {
			writeError(c, http.StatusBadRequest,
				service.Wrap("week:bad-format:"+w, service.ErrBadRequest))
			return
		}
		day = parsed
	} else {
		day = startOfTodayUTC()
	}
	weekStart, weekEnd, tradeDays, items, err := svc.GetWeekly(c.Request.Context(), day)
	if err != nil {
		writeTopListError(c, err)
		return
	}
	if len(items) == 0 {
		writeError(c, http.StatusNotFound, errors.New("no top_list rows in the week"))
		return
	}
	totalNet := decimal.Zero
	for _, it := range items {
		totalNet = totalNet.Add(it.TotalNet)
	}
	c.JSON(http.StatusOK, gin.H{
		"week_start":  weekStart.Format("2006-01-02"),
		"week_end":    weekEnd.Format("2006-01-02"),
		"trade_days":  tradeDays,
		"stock_count": len(items),
		"total_net":   totalNet,
		"items":       items,
	})
}

// GetTopListByCodeHandler serves GET /v1/top-list/code/:tsCode?days=N.
//
// Returns the most recent N daily snapshots for tsCode, oldest
// first. Default days=30, clamped to [1, 365]. Used by the
// per-stock history strip ("this stock hit the top list on N
// of the last 30 days").
func GetTopListByCodeHandler(c *gin.Context) {
	svc := mustTopListSvc(c)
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
		writeTopListError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"ts_code": tsCode,
		"days":    days,
		"count":   len(rows),
		"items":   rows,
	})
}

// mustTopListSvc pulls the top_list service singleton off the
// gin context. Returns nil after writing a 503 if the service
// is uninitialized. Mirrors mustForecastSvc / mustMarketSvc.
func mustTopListSvc(c *gin.Context) *service.TopListService {
	if global.AH_TOP_LIST_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("top_list service not initialized"))
		return nil
	}
	return global.AH_TOP_LIST_SVC
}

// writeTopListError maps service sentinels to HTTP status codes.
// Mirrors writeForecastError / writeServiceError so every handler
// in the package returns errors in the same shape.
func writeTopListError(c *gin.Context, err error) {
	switch {
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	default:
		global.AH_LOG.Error("top_list handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}

// Reference for any future reader: model.TopList is the on-wire
// JSON shape (it has json tags). When the model schema changes,
// re-check the bin JSON columns (none here — top_list has no
// embedded JSON blobs).
var _ = model.TopList{}
