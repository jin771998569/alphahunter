package service

import (
	"context"
	"time"

	"go.uber.org/zap"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"alphahunter/config"
	"alphahunter/facts"
	"alphahunter/model"
)

const defaultMarketFactsMaxQueryResults = 100

type MarketFactsService struct {
	db  *gorm.DB
	cfg config.Facts
	log *zap.Logger
}

var _ facts.FactQueryer = (*MarketFactsService)(nil)

func NewMarketFactsService(db *gorm.DB, cfg config.Facts, log *zap.Logger) *MarketFactsService {
	if db == nil {
		panic("market facts service requires a database")
	}
	if log == nil {
		log = zap.NewNop()
	}
	if cfg.MaxQueryResults <= 0 {
		cfg.MaxQueryResults = defaultMarketFactsMaxQueryResults
	}
	return &MarketFactsService{db: db, cfg: cfg, log: log}
}

func (s *MarketFactsService) Upsert(ctx context.Context, fact facts.Fact) (*model.MarketFact, error) {
	normalized, err := facts.NormalizeFact(fact)
	if err != nil {
		return nil, Wrap("MarketFactsService:normalize", ErrBadRequest)
	}
	row := factModel(normalized)
	err = s.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns: []clause.Column{
			{Name: "subject_type"}, {Name: "subject_id"}, {Name: "metric"},
			{Name: "observed_at"}, {Name: "source"},
		},
		DoUpdates: clause.AssignmentColumns([]string{
			"domain", "value", "numeric_value", "unit", "as_of", "source_record_id",
			"source_url", "freshness", "confidence", "updated_at",
		}),
	}).Create(&row).Error
	if err != nil {
		return nil, Wrap("MarketFactsService:upsert", err)
	}
	if row.ID == 0 {
		if err := s.db.WithContext(ctx).Where(
			"subject_type = ? AND subject_id = ? AND metric = ? AND observed_at = ? AND source = ?",
			row.SubjectType, row.SubjectID, row.Metric, row.ObservedAt, row.Source,
		).First(&row).Error; err != nil {
			return nil, Wrap("MarketFactsService:reload", err)
		}
	}
	if normalized.SourceRecordID != "" {
		source := model.MarketFactSource{
			FactID:         row.ID,
			Source:         string(normalized.Source),
			SourceRecordID: normalized.SourceRecordID,
			SourceURL:      normalized.SourceURL,
			FetchedAt:      time.Now().UTC(),
		}
		if err := s.db.WithContext(ctx).Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "fact_id"}, {Name: "source"}, {Name: "source_record_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"source_url", "fetched_at", "updated_at"}),
		}).Create(&source).Error; err != nil {
			return nil, Wrap("MarketFactsService:upsert-source", err)
		}
	}
	return &row, nil
}

func (s *MarketFactsService) GetLatestFact(ctx context.Context, query facts.FactQuery) (*facts.Fact, error) {
	rows, err := s.GetFacts(ctx, query)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, ErrNotFound
	}
	return &rows[0], nil
}

func (s *MarketFactsService) GetFactHistory(ctx context.Context, query facts.FactQuery) ([]facts.Fact, error) {
	return s.GetFacts(ctx, query)
}

func (s *MarketFactsService) GetFacts(ctx context.Context, query facts.FactQuery) ([]facts.Fact, error) {
	db := s.applyFactQuery(s.db.WithContext(ctx).Model(&model.MarketFact{}), query)
	var rows []model.MarketFact
	if err := db.Order("observed_at DESC").Order(sourcePriorityOrder()).Order("id DESC").Limit(s.cfg.MaxQueryResults).Find(&rows).Error; err != nil {
		return nil, Wrap("MarketFactsService:get-facts", err)
	}
	result := make([]facts.Fact, 0, len(rows))
	for _, row := range rows {
		result = append(result, factFromModel(row))
	}
	return result, nil
}

// GetConflicts returns source records for facts matching the query. Keeping
// these alternatives readable is important when providers disagree.
func (s *MarketFactsService) GetConflicts(ctx context.Context, query facts.FactQuery) ([]model.MarketFactSource, error) {
	db := s.db.WithContext(ctx).Model(&model.MarketFactSource{}).
		Joins("JOIN market_facts ON market_facts.id = market_fact_sources.fact_id")
	db = s.applyFactQuery(db, query)
	var rows []model.MarketFactSource
	if err := db.Order("market_fact_sources.fetched_at DESC, market_fact_sources.id DESC").Limit(s.cfg.MaxQueryResults).Find(&rows).Error; err != nil {
		return nil, Wrap("MarketFactsService:get-conflicts", err)
	}
	return rows, nil
}

func (s *MarketFactsService) applyFactQuery(db *gorm.DB, query facts.FactQuery) *gorm.DB {
	if query.SubjectType != "" {
		db = db.Where("market_facts.subject_type = ?", query.SubjectType)
	}
	if query.SubjectID != "" {
		db = db.Where("market_facts.subject_id = ?", query.SubjectID)
	}
	if len(query.SubjectIDs) > 0 {
		db = db.Where("market_facts.subject_id IN ?", query.SubjectIDs)
	}
	if query.Metric != "" {
		db = db.Where("market_facts.metric = ?", query.Metric)
	}
	if len(query.Metrics) > 0 {
		db = db.Where("market_facts.metric IN ?", query.Metrics)
	}
	if !query.Start.IsZero() {
		db = db.Where("market_facts.observed_at >= ?", query.Start)
	}
	if !query.End.IsZero() {
		db = db.Where("market_facts.observed_at <= ?", query.End)
	}
	if !query.AsOf.IsZero() {
		db = db.Where("market_facts.observed_at <= ?", query.AsOf)
	}
	return db
}

func sourcePriorityOrder() string {
	return "CASE source WHEN 'quote' THEN 1 WHEN 'kline' THEN 2 WHEN 'financial' THEN 3 WHEN 'news' THEN 4 WHEN 'industry' THEN 5 ELSE 99 END ASC"
}

func factModel(fact facts.Fact) model.MarketFact {
	return model.MarketFact{
		Domain:         string(fact.Domain),
		SubjectType:    string(fact.SubjectType),
		SubjectID:      fact.SubjectID,
		Metric:         fact.Metric,
		Value:          fact.Value,
		NumericValue:   fact.NumericValue,
		Unit:           fact.Unit,
		ObservedAt:     fact.ObservedAt,
		AsOf:           fact.AsOf,
		Source:         string(fact.Source),
		SourceRecordID: fact.SourceRecordID,
		SourceURL:      fact.SourceURL,
		Freshness:      string(fact.Freshness),
		Confidence:     fact.Confidence,
	}
}

func factFromModel(row model.MarketFact) facts.Fact {
	return facts.Fact{
		Domain:         facts.Domain(row.Domain),
		SubjectType:    facts.SubjectType(row.SubjectType),
		SubjectID:      row.SubjectID,
		Metric:         row.Metric,
		Value:          row.Value,
		NumericValue:   row.NumericValue,
		Unit:           row.Unit,
		ObservedAt:     row.ObservedAt,
		AsOf:           row.AsOf,
		Source:         facts.SourceKind(row.Source),
		SourceRecordID: row.SourceRecordID,
		SourceURL:      row.SourceURL,
		Freshness:      facts.Freshness(row.Freshness),
		Confidence:     row.Confidence,
	}
}
