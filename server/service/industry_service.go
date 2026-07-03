package service

import (
	"context"
	"strings"

	"gorm.io/gorm"

	"alphahunter/model"
)

// IndustryService serves the industry-classification API: list all
// industries, lookup one by code, and (the dashboard's most-used
// call) the inverse — which stocks belong to a given industry.
type IndustryService struct {
	db *gorm.DB
}

func NewIndustryService(db *gorm.DB) *IndustryService {
	if db == nil {
		panic("service.IndustryService: db is required")
	}
	return &IndustryService{db: db}
}

// List returns industries filtered by level (0 = all). Capped at
// 500 rows.
func (s *IndustryService) List(ctx context.Context, level int) ([]model.Industry, error) {
	q := s.db.WithContext(ctx).Model(&model.Industry{}).Order("level asc, code asc")
	if level > 0 {
		q = q.Where("level = ?", level)
	}
	var rows []model.Industry
	if err := q.Limit(500).Find(&rows).Error; err != nil {
		return nil, Wrap("IndustryService:List", err)
	}
	return rows, nil
}

// StocksByIndustry returns active stocks whose industry_code matches
// `industry` (the industry.code value, e.g. "BK0446"). Capped at 200
// rows; default 50.
type IndustryStock struct {
	TSCode       string  `json:"ts_code"`
	Symbol       string  `json:"symbol"`
	Name         string  `json:"name"`
	Industry     *string `json:"industry,omitempty"`
	IndustryCode *string `json:"industry_code,omitempty"`
	Market       string  `json:"market"`
	ListDate     *string `json:"list_date,omitempty"`
	IsActive     int     `json:"is_active"`
}

func (s *IndustryService) StocksByIndustry(ctx context.Context, industry string, limit int) ([]IndustryStock, error) {
	industry = strings.TrimSpace(industry)
	if industry == "" {
		return nil, Wrap("IndustryService:StocksByIndustry:empty", ErrBadRequest)
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	var rows []model.Stock
	if err := s.db.WithContext(ctx).Where("industry_code = ?", industry).
		Order("ts_code asc").Limit(limit).Find(&rows).Error; err != nil {
		return nil, Wrap("IndustryService:StocksByIndustry", err)
	}
	out := make([]IndustryStock, 0, len(rows))
	for _, st := range rows {
		item := IndustryStock{
			TSCode:   st.TSCode,
			Symbol:   st.Symbol,
			Name:     st.Name,
			Market:   st.Market,
			IsActive: st.IsActive,
		}
		if st.IndustryCode.Valid {
			s := st.IndustryCode.String
			item.IndustryCode = &s
		}
		if st.Industry.Valid {
			s := st.Industry.String
			item.Industry = &s
		}
		if st.ListDate.Valid {
			s := st.ListDate.Time.Format("2006-01-02")
			item.ListDate = &s
		}
		out = append(out, item)
	}
	return out, nil
}