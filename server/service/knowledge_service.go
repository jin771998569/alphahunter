package service

import (
	"context"
	"errors"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"go.uber.org/zap"
	"gorm.io/gorm"

	"alphahunter/config"
	"alphahunter/knowledge"
	"alphahunter/model"
)

const (
	defaultKnowledgeMaxUploadBytes    int64 = 10 * 1024 * 1024
	defaultKnowledgeMaxDocumentRunes        = 200000
	defaultKnowledgeChunkSizeRunes          = 1600
	defaultKnowledgeChunkOverlapRunes       = 160
	defaultKnowledgeSearchMaxResults        = 20
)

type IngestDocumentRequest struct {
	OwnerID     int64
	Title       string
	MediaType   string
	SourceURL   string
	PublishedAt time.Time
	Content     string
}

type KnowledgeService struct {
	db  *gorm.DB
	cfg config.Knowledge
	log *zap.Logger
}

type knowledgeSearchRow struct {
	ChunkID     uint64    `gorm:"column:chunk_id"`
	DocumentID  uint64    `gorm:"column:document_id"`
	OwnerID     int64     `gorm:"column:owner_id"`
	Title       string    `gorm:"column:title"`
	SourceKind  string    `gorm:"column:source_kind"`
	SourceURL   string    `gorm:"column:source_url"`
	Content     string    `gorm:"column:content"`
	Locator     string    `gorm:"column:locator"`
	PublishedAt time.Time `gorm:"column:published_at"`
	IngestedAt  time.Time `gorm:"column:ingested_at"`
}

var _ knowledge.Searcher = (*KnowledgeService)(nil)

func NewKnowledgeService(db *gorm.DB, cfg config.Knowledge, log *zap.Logger) *KnowledgeService {
	if db == nil {
		panic("knowledge service requires a database")
	}
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.MaxUploadBytes <= 0 {
		cfg.MaxUploadBytes = defaultKnowledgeMaxUploadBytes
	}
	if cfg.MaxDocumentRunes <= 0 {
		cfg.MaxDocumentRunes = defaultKnowledgeMaxDocumentRunes
	}
	if cfg.ChunkSizeRunes <= 0 {
		cfg.ChunkSizeRunes = defaultKnowledgeChunkSizeRunes
	}
	if cfg.ChunkOverlapRunes < 0 || cfg.ChunkOverlapRunes >= cfg.ChunkSizeRunes {
		cfg.ChunkOverlapRunes = defaultKnowledgeChunkOverlapRunes
		if cfg.ChunkOverlapRunes >= cfg.ChunkSizeRunes {
			cfg.ChunkOverlapRunes = 0
		}
	}
	if cfg.SearchMaxResults <= 0 {
		cfg.SearchMaxResults = defaultKnowledgeSearchMaxResults
	}
	return &KnowledgeService{db: db, cfg: cfg, log: log}
}

func (s *KnowledgeService) IngestPersonalDocument(ctx context.Context, req IngestDocumentRequest) (*model.KnowledgeDocument, error) {
	if req.OwnerID <= 0 || !utf8.ValidString(req.Content) {
		return nil, ErrBadRequest
	}
	mediaType := strings.ToLower(strings.TrimSpace(req.MediaType))
	if mediaType == "" {
		mediaType = "text/plain"
	}
	if mediaType != "text/plain" && mediaType != "text/markdown" {
		return nil, ErrBadRequest
	}
	normalized := knowledge.NormalizeText(req.Content)
	if normalized == "" || utf8.RuneCountInString(normalized) > s.cfg.MaxDocumentRunes {
		return nil, ErrBadRequest
	}
	title := strings.TrimSpace(req.Title)
	if title == "" {
		title = "Untitled document"
	}
	hash := knowledge.SHA256Hex(normalized)
	var existing model.KnowledgeDocument
	err := s.db.WithContext(ctx).Where("owner_id = ? AND content_hash = ?", req.OwnerID, hash).First(&existing).Error
	if err == nil {
		if existing.Status == knowledge.DocumentStatusReady {
			return &existing, nil
		}
		return nil, Wrap("KnowledgeService:duplicate-pending", ErrConflict)
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, Wrap("KnowledgeService:find-duplicate", err)
	}

	now := time.Now()
	doc := &model.KnowledgeDocument{
		OwnerID:     req.OwnerID,
		Title:       title,
		SourceKind:  knowledge.SourceKindPersonal,
		MediaType:   mediaType,
		SourceURL:   strings.TrimSpace(req.SourceURL),
		ContentHash: hash,
		RawContent:  normalized,
		PublishedAt: req.PublishedAt,
		IngestedAt:  now,
		Status:      knowledge.DocumentStatusPending,
	}
	if err := s.db.WithContext(ctx).Create(doc).Error; err != nil {
		if isUniqueViolation(err) {
			return nil, Wrap("KnowledgeService:duplicate", ErrConflict)
		}
		return nil, Wrap("KnowledgeService:create-document", err)
	}
	chunks, err := knowledge.ChunkText(title, normalized, knowledge.ChunkOptions{
		MaxRunes:     s.cfg.ChunkSizeRunes,
		OverlapRunes: s.cfg.ChunkOverlapRunes,
	})
	if err != nil {
		s.markKnowledgeDocumentFailed(ctx, doc.ID, err)
		return nil, Wrap("KnowledgeService:chunk-document", ErrBadRequest)
	}
	if len(chunks) == 0 {
		s.markKnowledgeDocumentFailed(ctx, doc.ID, errors.New("empty document"))
		return nil, ErrBadRequest
	}
	err = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		rows := make([]model.KnowledgeChunk, 0, len(chunks))
		for _, chunk := range chunks {
			rows = append(rows, model.KnowledgeChunk{
				DocumentID:  doc.ID,
				ChunkIndex:  chunk.Index,
				Heading:     chunk.Heading,
				Content:     chunk.Content,
				StartOffset: chunk.StartOffset,
				EndOffset:   chunk.EndOffset,
				ContentHash: chunk.ContentHash,
				Locator:     chunk.Locator,
				TokenCount:  chunk.TokenCount,
			})
		}
		if err := tx.Create(&rows).Error; err != nil {
			return err
		}
		return tx.Model(&model.KnowledgeDocument{}).Where("id = ? AND owner_id = ?", doc.ID, req.OwnerID).
			Updates(map[string]interface{}{"status": knowledge.DocumentStatusReady, "error_message": ""}).Error
	})
	if err != nil {
		s.markKnowledgeDocumentFailed(ctx, doc.ID, err)
		return nil, Wrap("KnowledgeService:store-chunks", err)
	}
	doc.Status = knowledge.DocumentStatusReady
	doc.ErrorMessage = ""
	return doc, nil
}

func (s *KnowledgeService) markKnowledgeDocumentFailed(ctx context.Context, id uint64, cause error) {
	message := "knowledge ingestion failed"
	if cause != nil {
		message = cause.Error()
	}
	_ = s.db.WithContext(ctx).Model(&model.KnowledgeDocument{}).Where("id = ?", id).
		Updates(map[string]interface{}{"status": knowledge.DocumentStatusFailed, "error_message": message})
}

func (s *KnowledgeService) ListDocuments(ctx context.Context, ownerID int64, limit, offset int) ([]model.KnowledgeDocument, int64, error) {
	if ownerID <= 0 {
		return nil, 0, ErrBadRequest
	}
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	query := s.db.WithContext(ctx).Model(&model.KnowledgeDocument{}).Where("owner_id = ?", ownerID)
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, Wrap("KnowledgeService:count-documents", err)
	}
	var docs []model.KnowledgeDocument
	if err := query.Order("created_at DESC, id DESC").Limit(limit).Offset(offset).Find(&docs).Error; err != nil {
		return nil, 0, Wrap("KnowledgeService:list-documents", err)
	}
	return docs, total, nil
}

func (s *KnowledgeService) GetDocument(ctx context.Context, ownerID int64, id uint64) (*model.KnowledgeDocument, []model.KnowledgeChunk, error) {
	if ownerID <= 0 || id == 0 {
		return nil, nil, ErrBadRequest
	}
	var doc model.KnowledgeDocument
	if err := s.db.WithContext(ctx).Where("id = ? AND owner_id = ?", id, ownerID).First(&doc).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, Wrap("KnowledgeService:get-document", err)
	}
	var chunks []model.KnowledgeChunk
	if err := s.db.WithContext(ctx).Where("document_id = ?", doc.ID).Order("chunk_index ASC").Find(&chunks).Error; err != nil {
		return nil, nil, Wrap("KnowledgeService:get-chunks", err)
	}
	return &doc, chunks, nil
}

func (s *KnowledgeService) DeleteDocument(ctx context.Context, ownerID int64, id uint64) error {
	if ownerID <= 0 || id == 0 {
		return ErrBadRequest
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var doc model.KnowledgeDocument
		if err := tx.Where("id = ? AND owner_id = ?", id, ownerID).First(&doc).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if err := tx.Where("document_id = ?", id).Delete(&model.KnowledgeChunk{}).Error; err != nil {
			return err
		}
		return tx.Delete(&doc).Error
	})
}

func (s *KnowledgeService) Search(ctx context.Context, q knowledge.SearchQuery) ([]knowledge.Evidence, error) {
	if q.OwnerID <= 0 || strings.TrimSpace(q.Text) == "" {
		return nil, ErrBadRequest
	}
	limit := q.Limit
	if limit <= 0 || limit > s.cfg.SearchMaxResults {
		limit = s.cfg.SearchMaxResults
	}
	phrase := strings.ToLower(strings.TrimSpace(q.Text))
	var rows []knowledgeSearchRow
	query := s.db.WithContext(ctx).Table("knowledge_chunks").
		Select("knowledge_chunks.id AS chunk_id, knowledge_chunks.document_id AS document_id, knowledge_chunks.content AS content, knowledge_chunks.locator AS locator, knowledge_documents.owner_id AS owner_id, knowledge_documents.title AS title, knowledge_documents.source_kind AS source_kind, knowledge_documents.source_url AS source_url, knowledge_documents.published_at AS published_at, knowledge_documents.ingested_at AS ingested_at").
		Joins("JOIN knowledge_documents ON knowledge_documents.id = knowledge_chunks.document_id").
		Where("knowledge_documents.owner_id = ? AND knowledge_documents.status = ?", q.OwnerID, knowledge.DocumentStatusReady).
		Where("LOWER(knowledge_chunks.content) LIKE ? OR LOWER(knowledge_documents.title) LIKE ?", "%"+phrase+"%", "%"+phrase+"%")
	if err := query.Find(&rows).Error; err != nil {
		return nil, Wrap("KnowledgeService:search", err)
	}
	evidence := make([]knowledge.Evidence, 0, len(rows))
	for _, row := range rows {
		if !q.AsOf.IsZero() && row.PublishedAt.After(q.AsOf) {
			continue
		}
		content := strings.ToLower(row.Content)
		score := float64(countOccurrences(content, phrase))
		if strings.Contains(strings.ToLower(row.Title), phrase) {
			score += 2
		}
		if strings.Contains(content, phrase) {
			score += 1
		}
		if score == 0 {
			continue
		}
		evidence = append(evidence, knowledge.Evidence{
			DocumentID:  row.DocumentID,
			ChunkID:     row.ChunkID,
			OwnerID:     row.OwnerID,
			Title:       row.Title,
			SourceKind:  row.SourceKind,
			SourceURL:   row.SourceURL,
			Content:     row.Content,
			Locator:     row.Locator,
			PublishedAt: row.PublishedAt,
			IngestedAt:  row.IngestedAt,
			Score:       score,
		})
	}
	sort.SliceStable(evidence, func(i, j int) bool {
		if evidence[i].Score != evidence[j].Score {
			return evidence[i].Score > evidence[j].Score
		}
		if !evidence[i].PublishedAt.Equal(evidence[j].PublishedAt) {
			return evidence[i].PublishedAt.After(evidence[j].PublishedAt)
		}
		return evidence[i].ChunkID < evidence[j].ChunkID
	})
	if len(evidence) > limit {
		evidence = evidence[:limit]
	}
	return evidence, nil
}

func countOccurrences(text, needle string) int {
	if needle == "" {
		return 0
	}
	count := 0
	for start := 0; ; {
		idx := strings.Index(text[start:], needle)
		if idx < 0 {
			return count
		}
		count++
		start += idx + len(needle)
		if start >= len(text) {
			return count
		}
	}
}
