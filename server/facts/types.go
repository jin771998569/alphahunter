package facts

import (
	"context"
	"time"
)

type Domain string

const (
	DomainMarket    Domain = "market"
	DomainFinancial Domain = "financial"
	DomainNews      Domain = "news"
	DomainIndustry  Domain = "industry"
)

type SubjectType string

const (
	SubjectStock    SubjectType = "stock"
	SubjectIndex    SubjectType = "index"
	SubjectIndustry SubjectType = "industry"
	SubjectMarket   SubjectType = "market"
)

type Freshness string

const (
	FreshnessRealtime Freshness = "realtime"
	FreshnessIntraday Freshness = "intraday"
	FreshnessDaily    Freshness = "daily"
	FreshnessStale    Freshness = "stale"
	FreshnessUnknown  Freshness = "unknown"
)

type SourceKind string

const (
	SourceUnknown   SourceKind = "unknown"
	SourceQuote     SourceKind = "quote"
	SourceKline     SourceKind = "kline"
	SourceFinancial SourceKind = "financial"
	SourceNews      SourceKind = "news"
	SourceIndustry  SourceKind = "industry"
)

type Fact struct {
	Domain         Domain      `json:"domain"`
	SubjectType    SubjectType `json:"subject_type"`
	SubjectID      string      `json:"subject_id"`
	Metric         string      `json:"metric"`
	Value          string      `json:"value"`
	NumericValue   string      `json:"numeric_value,omitempty"`
	Unit           string      `json:"unit,omitempty"`
	ObservedAt     time.Time   `json:"observed_at"`
	AsOf           time.Time   `json:"as_of,omitempty"`
	Source         SourceKind  `json:"source"`
	SourceRecordID string      `json:"source_record_id,omitempty"`
	SourceURL      string      `json:"source_url,omitempty"`
	Freshness      Freshness   `json:"freshness"`
	Confidence     float64     `json:"confidence,omitempty"`
}

type FactQuery struct {
	SubjectType SubjectType
	SubjectID   string
	SubjectIDs  []string
	Metric      string
	Metrics     []string
	Start       time.Time
	End         time.Time
	AsOf        time.Time
}

type FactQueryer interface {
	GetLatestFact(context.Context, FactQuery) (*Fact, error)
	GetFactHistory(context.Context, FactQuery) ([]Fact, error)
	GetFacts(context.Context, FactQuery) ([]Fact, error)
}
