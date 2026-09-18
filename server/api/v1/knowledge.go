package v1

import (
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"alphahunter/knowledge"
	"alphahunter/middleware"
	"alphahunter/service"
)

type KnowledgeHandler struct {
	svc            *service.KnowledgeService
	maxUploadBytes int64
}

func NewKnowledgeHandler(svc *service.KnowledgeService, maxUploadBytes int64) *KnowledgeHandler {
	if maxUploadBytes <= 0 {
		maxUploadBytes = 10 * 1024 * 1024
	}
	return &KnowledgeHandler{svc: svc, maxUploadBytes: maxUploadBytes}
}

// PostDocument accepts a private .txt/.md/.markdown multipart upload.
func (h *KnowledgeHandler) PostDocument(c *gin.Context) {
	uid, ok := knowledgeUserID(c)
	if !ok {
		return
	}
	file, header, err := c.Request.FormFile("file")
	if err != nil {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:file", service.ErrBadRequest))
		return
	}
	defer file.Close()
	ext := strings.ToLower(filepath.Ext(header.Filename))
	var mediaType string
	switch ext {
	case ".md", ".markdown":
		mediaType = "text/markdown"
	case ".txt":
		mediaType = "text/plain"
	default:
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:extension", service.ErrBadRequest))
		return
	}
	if contentType := strings.ToLower(strings.TrimSpace(strings.Split(header.Header.Get("Content-Type"), ";")[0])); contentType != "" && contentType != "text/plain" && contentType != "text/markdown" {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:media-type", service.ErrBadRequest))
		return
	}
	limited := io.LimitReader(file, h.maxUploadBytes+1)
	content, err := io.ReadAll(limited)
	if err != nil {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:read", service.ErrBadRequest))
		return
	}
	if int64(len(content)) > h.maxUploadBytes {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:size", service.ErrBadRequest))
		return
	}
	var publishedAt time.Time
	if raw := strings.TrimSpace(c.PostForm("published_at")); raw != "" {
		publishedAt, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(c, http.StatusBadRequest, service.Wrap("knowledge:published-at", service.ErrBadRequest))
			return
		}
	}
	doc, err := h.svc.IngestPersonalDocument(c.Request.Context(), service.IngestDocumentRequest{
		OwnerID:     uid,
		Title:       c.PostForm("title"),
		MediaType:   mediaType,
		SourceURL:   c.PostForm("source_url"),
		PublishedAt: publishedAt,
		Content:     string(content),
	})
	if err != nil {
		writeServiceError(c, "Knowledge.Ingest", err)
		return
	}
	c.JSON(http.StatusCreated, doc)
}

func (h *KnowledgeHandler) ListDocuments(c *gin.Context) {
	uid, ok := knowledgeUserID(c)
	if !ok {
		return
	}
	limit, offset, err := parseKnowledgePagination(c)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	docs, total, err := h.svc.ListDocuments(c.Request.Context(), uid, limit, offset)
	if err != nil {
		writeServiceError(c, "Knowledge.List", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": docs, "total": total, "limit": limit, "offset": offset})
}

func (h *KnowledgeHandler) GetDocument(c *gin.Context) {
	uid, ok := knowledgeUserID(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:id", service.ErrBadRequest))
		return
	}
	doc, chunks, err := h.svc.GetDocument(c.Request.Context(), uid, id)
	if err != nil {
		writeServiceError(c, "Knowledge.Get", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"document": doc, "chunks": chunks})
}

func (h *KnowledgeHandler) DeleteDocument(c *gin.Context) {
	uid, ok := knowledgeUserID(c)
	if !ok {
		return
	}
	id, err := strconv.ParseUint(c.Param("id"), 10, 64)
	if err != nil || id == 0 {
		writeError(c, http.StatusBadRequest, service.Wrap("knowledge:id", service.ErrBadRequest))
		return
	}
	if err := h.svc.DeleteDocument(c.Request.Context(), uid, id); err != nil {
		writeServiceError(c, "Knowledge.Delete", err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *KnowledgeHandler) Search(c *gin.Context) {
	uid, ok := knowledgeUserID(c)
	if !ok {
		return
	}
	limit, err := parseOptionalInt(c, "limit", 0)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	var asOf time.Time
	if raw := strings.TrimSpace(c.Query("as_of")); raw != "" {
		asOf, err = time.Parse(time.RFC3339, raw)
		if err != nil {
			writeError(c, http.StatusBadRequest, service.Wrap("knowledge:as-of", service.ErrBadRequest))
			return
		}
	}
	items, err := h.svc.Search(c.Request.Context(), knowledgeSearchQuery(uid, c.Query("q"), limit, asOf))
	if err != nil {
		writeServiceError(c, "Knowledge.Search", err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"items": items, "count": len(items)})
}

func knowledgeSearchQuery(ownerID int64, text string, limit int, asOf time.Time) knowledge.SearchQuery {
	return knowledge.SearchQuery{OwnerID: ownerID, Text: text, Limit: limit, AsOf: asOf}
}

func knowledgeUserID(c *gin.Context) (int64, bool) {
	uid := c.GetInt64(middleware.CtxUserID)
	if uid <= 0 {
		writeError(c, http.StatusUnauthorized, service.Wrap("knowledge:no-user", service.ErrUnauthorized))
		return 0, false
	}
	return uid, true
}

func parseKnowledgePagination(c *gin.Context) (int, int, error) {
	limit := 20
	offset := 0
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > 100 {
			return 0, 0, service.Wrap("knowledge:limit", service.ErrBadRequest)
		}
		limit = n
	}
	if raw := c.Query("offset"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 {
			return 0, 0, service.Wrap("knowledge:offset", service.ErrBadRequest)
		}
		offset = n
	}
	return limit, offset, nil
}
