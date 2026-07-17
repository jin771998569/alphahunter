package v1

import (
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"alphahunter/middleware"
	"alphahunter/service"
)

// WatchlistHandler bundles the watchlist endpoints.
type WatchlistHandler struct {
	svc *service.WatchlistService
}

func NewWatchlistHandler(svc *service.WatchlistService) *WatchlistHandler {
	return &WatchlistHandler{svc: svc}
}

// GetWatchlist GET /api/v1/watchlist — list current user's watchlist.
func (h *WatchlistHandler) GetWatchlist(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("watchlist:no-user", service.ErrUnauthorized))
		return
	}
	rows, err := h.svc.List(c.Request.Context(), uid)
	if err != nil {
		writeServiceError(c, "Watchlist.List", err)
		return
	}
	c.JSON(http.StatusOK, rows)
}

type addWatchlistReq struct {
	TSCode    string `json:"ts_code" binding:"required"`
	GroupName string `json:"group_name"`
	Note      string `json:"note"`
	SortOrder int    `json:"sort_order"`
}

// PostWatchlist POST /api/v1/watchlist — add a single item.
//
// 201 + {id}; 409 if already exists.
func (h *WatchlistHandler) PostWatchlist(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("watchlist:no-user", service.ErrUnauthorized))
		return
	}
	var req addWatchlistReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("watchlist:bad-json", service.ErrBadRequest))
		return
	}
	res, err := h.svc.Add(c.Request.Context(), uid, service.AddRequest{
		TSCode:    req.TSCode,
		GroupName: req.GroupName,
		Note:      req.Note,
		SortOrder: req.SortOrder,
	})
	if err != nil {
		writeServiceError(c, "Watchlist.Add", err)
		return
	}
	c.JSON(http.StatusCreated, res)
}

type addManyWatchlistReq struct {
	Items []addWatchlistReq `json:"items" binding:"required"`
}

type addManyWatchlistResp struct {
	Added int `json:"added"`
}

// PostWatchlistMany POST /api/v1/watchlist/many — bulk add.
//
// 200 + {added: N}; 重复跳过（idempotent）。
func (h *WatchlistHandler) PostWatchlistMany(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("watchlist:no-user", service.ErrUnauthorized))
		return
	}
	var req addManyWatchlistReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("watchlist:bad-json", service.ErrBadRequest))
		return
	}
	items := make([]service.AddRequest, len(req.Items))
	for i, it := range req.Items {
		items[i] = service.AddRequest{
			TSCode:    it.TSCode,
			GroupName: it.GroupName,
			Note:      it.Note,
			SortOrder: it.SortOrder,
		}
	}
	added, err := h.svc.AddMany(c.Request.Context(), uid, items)
	if err != nil {
		writeServiceError(c, "Watchlist.AddMany", err)
		return
	}
	c.JSON(http.StatusOK, addManyWatchlistResp{Added: added})
}

// DeleteWatchlist DELETE /api/v1/watchlist/:id — remove a single item.
func (h *WatchlistHandler) DeleteWatchlist(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("watchlist:no-user", service.ErrUnauthorized))
		return
	}
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("watchlist:bad-id", service.ErrBadRequest))
		return
	}
	if err := h.svc.Remove(c.Request.Context(), uid, id); err != nil {
		writeServiceError(c, "Watchlist.Remove", err)
		return
	}
	c.Status(http.StatusNoContent)
}

type patchWatchlistReq struct {
	Note      *string `json:"note"`
	GroupName *string `json:"group_name"`
}

// PatchWatchlist PATCH /api/v1/watchlist/:id — update note / group.
func (h *WatchlistHandler) PatchWatchlist(c *gin.Context) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid == 0 {
		writeError(c, http.StatusUnauthorized,
			service.Wrap("watchlist:no-user", service.ErrUnauthorized))
		return
	}
	idStr := c.Param("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil || id <= 0 {
		writeError(c, http.StatusBadRequest,
			service.Wrap("watchlist:bad-id", service.ErrBadRequest))
		return
	}
	var req patchWatchlistReq
	if err := c.ShouldBindJSON(&req); err != nil {
		writeError(c, http.StatusBadRequest,
			service.Wrap("watchlist:bad-json", service.ErrBadRequest))
		return
	}
	if req.Note != nil {
		if err := h.svc.UpdateNote(c.Request.Context(), uid, id, req.Note); err != nil {
			writeServiceError(c, "Watchlist.UpdateNote", err)
			return
		}
	}
	if req.GroupName != nil {
		if err := h.svc.SetGroup(c.Request.Context(), uid, id, *req.GroupName); err != nil {
			writeServiceError(c, "Watchlist.SetGroup", err)
			return
		}
	}
	c.Status(http.StatusNoContent)
}
