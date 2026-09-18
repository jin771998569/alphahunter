package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.uber.org/zap"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/knowledge"
	"alphahunter/model"
)

func knowledgeTestConfig() config.Knowledge {
	return config.Knowledge{
		Enabled:           true,
		MaxUploadBytes:    10 * 1024 * 1024,
		MaxDocumentRunes:  200000,
		ChunkSizeRunes:    80,
		ChunkOverlapRunes: 10,
		SearchMaxResults:  20,
	}
}

func setupKnowledgeTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&model.KnowledgeDocument{}, &model.KnowledgeChunk{}); err != nil {
		t.Fatalf("automigrate knowledge: %v", err)
	}
	return db
}

func TestKnowledgeService_IngestsNormalizedChunks(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	doc, err := svc.IngestPersonalDocument(context.Background(), IngestDocumentRequest{
		OwnerID:   7,
		Title:     " Research note ",
		MediaType: "text/markdown",
		Content:   "# Thesis\r\n\r\nAlpha  \r\nBeta",
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if doc.Status != knowledge.DocumentStatusReady || doc.Title != "Research note" {
		t.Fatalf("unexpected document: %+v", doc)
	}
	var chunks []model.KnowledgeChunk
	if err := svc.db.Where("document_id = ?", doc.ID).Order("chunk_index ASC").Find(&chunks).Error; err != nil {
		t.Fatalf("load chunks: %v", err)
	}
	if len(chunks) == 0 || chunks[0].Content != "# Thesis\n\nAlpha\nBeta" {
		t.Fatalf("unexpected chunks: %+v", chunks)
	}
	if chunks[0].Locator != "chunk:0" || chunks[0].ContentHash == "" {
		t.Fatalf("chunk provenance missing: %+v", chunks[0])
	}
}

func TestKnowledgeService_DeduplicatesPerOwnerByContentHash(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	ctx := context.Background()
	first, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, Title: "one", Content: "same"})
	if err != nil {
		t.Fatalf("first ingest: %v", err)
	}
	second, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, Title: "renamed", Content: " same\n"})
	if err != nil {
		t.Fatalf("duplicate ingest: %v", err)
	}
	if first.ID != second.ID {
		t.Fatalf("duplicate created a new document: %d != %d", first.ID, second.ID)
	}
	var count int64
	if err := svc.db.Model(&model.KnowledgeDocument{}).Where("owner_id = ?", 1).Count(&count).Error; err != nil {
		t.Fatalf("count documents: %v", err)
	}
	if count != 1 {
		t.Fatalf("document count = %d, want 1", count)
	}
}

func TestKnowledgeService_AllowsSameContentForDifferentOwners(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	ctx := context.Background()
	one, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, Content: "same"})
	if err != nil {
		t.Fatalf("owner 1 ingest: %v", err)
	}
	two, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 2, Content: "same"})
	if err != nil {
		t.Fatalf("owner 2 ingest: %v", err)
	}
	if one.ID == two.ID || one.OwnerID == two.OwnerID {
		t.Fatalf("documents were not owner-scoped: %+v / %+v", one, two)
	}
}

func TestKnowledgeService_RejectsOversizedAndUnsupportedDocuments(t *testing.T) {
	cfg := knowledgeTestConfig()
	cfg.MaxDocumentRunes = 4
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), cfg, zap.NewNop())
	ctx := context.Background()
	if _, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, Content: "12345"}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("oversized document error = %v, want ErrBadRequest", err)
	}
	if _, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, MediaType: "application/pdf", Content: "ok"}); !errors.Is(err, ErrBadRequest) {
		t.Fatalf("unsupported media error = %v, want ErrBadRequest", err)
	}
}

func TestKnowledgeService_SearchReturnsEvidenceForOwner(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	ctx := context.Background()
	published := time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)
	if _, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, Title: "Alpha", PublishedAt: published, Content: "Alpha market thesis and alpha risk"}); err != nil {
		t.Fatalf("owner 1 ingest: %v", err)
	}
	if _, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 2, Title: "Private", Content: "Alpha market thesis"}); err != nil {
		t.Fatalf("owner 2 ingest: %v", err)
	}
	results, err := svc.Search(ctx, knowledge.SearchQuery{OwnerID: 1, Text: "alpha", Limit: 10})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(results) != 1 || results[0].OwnerID != 1 || results[0].Title != "Alpha" || results[0].Locator != "chunk:0" {
		t.Fatalf("unexpected evidence: %+v", results)
	}
	if results[0].Score <= 0 || results[0].Content == "" {
		t.Fatalf("evidence lacks score/content: %+v", results[0])
	}
}

func TestKnowledgeService_SearchHonorsAsOf(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	ctx := context.Background()
	published := time.Date(2026, 9, 17, 10, 0, 0, 0, time.UTC)
	if _, err := svc.IngestPersonalDocument(ctx, IngestDocumentRequest{OwnerID: 1, PublishedAt: published, Content: "alpha"}); err != nil {
		t.Fatalf("ingest: %v", err)
	}
	results, err := svc.Search(ctx, knowledge.SearchQuery{OwnerID: 1, Text: "alpha", AsOf: published.Add(-time.Minute)})
	if err != nil {
		t.Fatalf("search as-of: %v", err)
	}
	if len(results) != 0 {
		t.Fatalf("as-of search returned %d future results", len(results))
	}
}

func TestKnowledgeService_DeleteRequiresOwner(t *testing.T) {
	svc := NewKnowledgeService(setupKnowledgeTestDB(t), knowledgeTestConfig(), zap.NewNop())
	doc, err := svc.IngestPersonalDocument(context.Background(), IngestDocumentRequest{OwnerID: 1, Content: "private"})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if err := svc.DeleteDocument(context.Background(), 2, doc.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong-owner delete = %v, want ErrNotFound", err)
	}
	if err := svc.DeleteDocument(context.Background(), 1, doc.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
}
