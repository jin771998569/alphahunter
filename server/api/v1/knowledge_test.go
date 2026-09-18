package v1

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"testing"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"alphahunter/config"
	"alphahunter/middleware"
	"alphahunter/model"
	"alphahunter/service"
)

func setupKnowledgeHandler(t *testing.T) (*gin.Engine, *gorm.DB) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file:knowledge_handler_"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.KnowledgeDocument{}, &model.KnowledgeChunk{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	svc := service.NewKnowledgeService(db, config.Knowledge{
		Enabled:           true,
		MaxUploadBytes:    1024,
		MaxDocumentRunes:  10000,
		ChunkSizeRunes:    1000,
		ChunkOverlapRunes: 50,
		SearchMaxResults:  20,
	}, zap.NewNop())
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Set(middleware.CtxUserID, int64(42))
		c.Next()
	})
	h := NewKnowledgeHandler(svc, 1024)
	r.POST("/documents", h.PostDocument)
	r.GET("/documents", h.ListDocuments)
	r.GET("/documents/:id", h.GetDocument)
	r.DELETE("/documents/:id", h.DeleteDocument)
	r.GET("/search", h.Search)
	return r, db
}

func multipartRequest(t *testing.T, content string) (*http.Request, string) {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreatePart(textproto.MIMEHeader{
		"Content-Disposition": []string{`form-data; name="file"; filename="note.md"`},
		"Content-Type":        []string{"text/markdown"},
	})
	if err != nil {
		t.Fatalf("create form file: %v", err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatalf("write form file: %v", err)
	}
	if err := writer.WriteField("title", "Quarterly thesis"); err != nil {
		t.Fatalf("write title: %v", err)
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close multipart: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/documents", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return req, writer.FormDataContentType()
}

func TestKnowledgeHandler_UploadAndSearch(t *testing.T) {
	r, _ := setupKnowledgeHandler(t)
	req, _ := multipartRequest(t, "# Alpha\n\nMarket thesis")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusCreated {
		t.Fatalf("upload status = %d, body = %s", w.Code, w.Body.String())
	}
	var uploaded map[string]interface{}
	if err := json.Unmarshal(w.Body.Bytes(), &uploaded); err != nil {
		t.Fatalf("decode upload: %v", err)
	}
	if uploaded["title"] != "Quarterly thesis" {
		t.Fatalf("upload response = %v", uploaded)
	}

	search := httptest.NewRecorder()
	r.ServeHTTP(search, httptest.NewRequest(http.MethodGet, "/search?q=market", nil))
	if search.Code != http.StatusOK || !bytes.Contains(search.Body.Bytes(), []byte("Market thesis")) {
		t.Fatalf("search response status=%d body=%s", search.Code, search.Body.String())
	}
}

func TestKnowledgeHandler_RejectsOversizeUpload(t *testing.T) {
	r, _ := setupKnowledgeHandler(t)
	req, _ := multipartRequest(t, string(bytes.Repeat([]byte("x"), 1025)))
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("oversize status = %d, body = %s", w.Code, w.Body.String())
	}
}

func TestKnowledgeHandler_RequiresAuthenticationContext(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	h := NewKnowledgeHandler(service.NewKnowledgeService(db, config.Knowledge{}, zap.NewNop()), 1024)
	r := gin.New()
	r.GET("/search", h.Search)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/search?q=x", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", w.Code)
	}
}
