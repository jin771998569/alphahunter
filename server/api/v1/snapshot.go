package v1

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/middleware"
	"alphahunter/service"
)

// SnapshotHandler bundles the portfolio-snapshot endpoints.
type SnapshotHandler struct {
	svc *service.SnapshotService
}

func NewSnapshotHandler(svc *service.SnapshotService) *SnapshotHandler {
	return &SnapshotHandler{svc: svc}
}

// PostSnapshot POST /api/v1/portfolios/:id/snapshots — manual trigger.
//
// 201 + snapshot view. Daily job 之外给前端"立即落一条"的能力（例如刚
// 调完仓想立刻看曲线更新）。
func (h *SnapshotHandler) PostSnapshot(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("snap:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	view, err := h.svc.Take(c.Request.Context(), uid, pid)
	if err != nil {
		writeServiceError(c, "Snapshot.Take", err)
		return
	}
	c.JSON(http.StatusCreated, view)
}

// GetSnapshots GET /api/v1/portfolios/:id/snapshots?from=YYYY-MM-DD&to=YYYY-MM-DD
//
// 返回时间序列表，给前端 echarts 画收益率曲线。
func (h *SnapshotHandler) GetSnapshots(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("snap:no-user", service.ErrUnauthorized))
		return
	}
	pid, ok := parseIDParam(c)
	if !ok {
		return
	}
	var fromPtr, toPtr *time.Time
	if v := c.Query("from"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			writeError(c, http.StatusBadRequest,
				service.Wrap("snap:bad-from", service.ErrBadRequest))
			return
		}
		fromPtr = &t
	}
	if v := c.Query("to"); v != "" {
		t, err := time.Parse("2006-01-02", v)
		if err != nil {
			writeError(c, http.StatusBadRequest,
				service.Wrap("snap:bad-to", service.ErrBadRequest))
			return
		}
		toPtr = &t
	}
	rows, err := h.svc.List(c.Request.Context(), uid, pid, fromPtr, toPtr)
	if err != nil {
		writeServiceError(c, "Snapshot.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}
