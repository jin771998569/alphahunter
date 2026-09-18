package service

import (
	"fmt"
	"strconv"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/facts"
	"alphahunter/model"
)

func QuoteFacts(row model.QuoteRealtime) []facts.Fact {
	result := make([]facts.Fact, 0, 7)
	appendDecimalFact(&result, facts.Fact{
		Domain: facts.DomainMarket, SubjectType: facts.SubjectStock, SubjectID: row.TSCode,
		ObservedAt: row.SnapshotTime, Source: facts.SourceQuote, Freshness: facts.FreshnessRealtime,
		SourceRecordID: adapterRecordID(row.ID, row.SnapshotTime),
	}, "price", row.Price, "")
	appendDecimalFact(&result, facts.Fact{
		Domain: facts.DomainMarket, SubjectType: facts.SubjectStock, SubjectID: row.TSCode,
		ObservedAt: row.SnapshotTime, Source: facts.SourceQuote, Freshness: facts.FreshnessRealtime,
		SourceRecordID: adapterRecordID(row.ID, row.SnapshotTime),
	}, "amount", row.Amount, "")
	return result
}

func KlineFacts(row model.KlineDaily) []facts.Fact {
	result := make([]facts.Fact, 0, 10)
	base := facts.Fact{
		Domain: facts.DomainMarket, SubjectType: facts.SubjectStock, SubjectID: row.TSCode,
		ObservedAt: row.TradeDate, Source: facts.SourceKline, Freshness: facts.FreshnessDaily,
		SourceRecordID: adapterRecordID(row.ID, row.TradeDate),
	}
	appendDecimalFact(&result, base, "open", row.Open, "")
	appendDecimalFact(&result, base, "high", row.High, "")
	appendDecimalFact(&result, base, "low", row.Low, "")
	appendDecimalFact(&result, base, "close", row.Close, "")
	appendDecimalFact(&result, base, "change_pct", row.ChangePct, "percent")
	appendDecimalFact(&result, base, "vol", row.Vol, "")
	appendDecimalFact(&result, base, "amount", row.Amount, "")
	appendDecimalFact(&result, base, "turnover_rate", row.TurnoverRate, "percent")
	return result
}

func FinancialIncomeFacts(row model.FinancialIncome) []facts.Fact {
	result := make([]facts.Fact, 0, 9)
	base := financialBase(row.TSCode, row.ReportDate, row.AnnounceDate, row.ID)
	appendDecimalFact(&result, base, "total_revenue", row.TotalRevenue, "")
	appendDecimalFact(&result, base, "revenue", row.Revenue, "")
	appendDecimalFact(&result, base, "op_profit", row.OpProfit, "")
	appendDecimalFact(&result, base, "net_profit", row.NetProfit, "")
	appendDecimalFact(&result, base, "np_parent_yoy", row.NPParentYoY, "percent")
	appendDecimalFact(&result, base, "eps", row.EPS, "")
	return result
}

func FinancialIndicatorFacts(row model.FinancialIndicator) []facts.Fact {
	result := make([]facts.Fact, 0, 10)
	base := financialBase(row.TSCode, row.ReportDate, nil, row.ID)
	appendDecimalFact(&result, base, "roe", row.ROE, "percent")
	appendDecimalFact(&result, base, "roa", row.ROA, "percent")
	appendDecimalFact(&result, base, "gross_margin", row.GrossMargin, "percent")
	appendDecimalFact(&result, base, "net_margin", row.NetMargin, "percent")
	appendDecimalFact(&result, base, "debt_ratio", row.DebtRatio, "percent")
	appendDecimalFact(&result, base, "current_ratio", row.CurrentRatio, "")
	appendDecimalFact(&result, base, "pe_ttm", row.PeTTM, "")
	appendDecimalFact(&result, base, "pb", row.PB, "")
	appendDecimalFact(&result, base, "ps_ttm", row.PsTTM, "")
	appendDecimalFact(&result, base, "dividend_yield", row.DividendYield, "percent")
	return result
}

func FinancialBalanceFacts(row model.FinancialBalance) []facts.Fact {
	result := make([]facts.Fact, 0, 5)
	base := financialBase(row.TSCode, row.ReportDate, nil, row.ID)
	appendDecimalFact(&result, base, "total_assets", row.TotalAssets, "")
	appendDecimalFact(&result, base, "total_liab", row.TotalLiab, "")
	appendDecimalFact(&result, base, "total_equity", row.TotalEquity, "")
	appendDecimalFact(&result, base, "equity_parent", row.EquityParent, "")
	appendDecimalFact(&result, base, "debt_ratio", row.DebtRatio, "percent")
	return result
}

func FinancialCashflowFacts(row model.FinancialCashflow) []facts.Fact {
	result := make([]facts.Fact, 0, 3)
	base := financialBase(row.TSCode, row.ReportDate, nil, row.ID)
	appendDecimalFact(&result, base, "cfo", row.CFO, "")
	appendDecimalFact(&result, base, "cfi", row.CFI, "")
	appendDecimalFact(&result, base, "cff", row.CFF, "")
	return result
}

func NewsFacts(row model.News) []facts.Fact {
	base := facts.Fact{
		Domain: facts.DomainNews, SubjectType: facts.SubjectStock, SubjectID: row.TSCode,
		ObservedAt: row.PubTime, AsOf: row.PubTime, Source: facts.SourceNews,
		SourceRecordID: adapterRecordID(int(row.ID), row.PubTime), SourceURL: row.URL,
		Freshness: facts.FreshnessDaily,
	}
	result := make([]facts.Fact, 0, 2)
	if row.Title != "" {
		appendTextFact(&result, base, "news.title", row.Title, row.Category)
	}
	if row.Sentiment != "" {
		appendTextFact(&result, base, "news.sentiment", row.Sentiment, "")
	}
	return result
}

func financialBase(code string, reportDate time.Time, announceDate *time.Time, id int) facts.Fact {
	base := facts.Fact{
		Domain: facts.DomainFinancial, SubjectType: facts.SubjectStock, SubjectID: code,
		ObservedAt: reportDate, Source: facts.SourceFinancial, Freshness: facts.FreshnessDaily,
		SourceRecordID: adapterRecordID(id, reportDate),
	}
	if announceDate != nil {
		base.AsOf = *announceDate
	}
	return base
}

func appendDecimalFact(result *[]facts.Fact, base facts.Fact, metric string, value decimal.NullDecimal, unit string) {
	if !value.Valid {
		return
	}
	base.Metric = metric
	base.Value = value.Decimal.String()
	base.Unit = unit
	if normalized, err := facts.NormalizeFact(base); err == nil {
		*result = append(*result, normalized)
	}
}

func appendTextFact(result *[]facts.Fact, base facts.Fact, metric, value, unit string) {
	base.Metric = metric
	base.Value = value
	base.Unit = unit
	if normalized, err := facts.NormalizeFact(base); err == nil {
		*result = append(*result, normalized)
	}
}

func adapterRecordID(id int, observedAt time.Time) string {
	if id > 0 {
		return strconv.Itoa(id)
	}
	return fmt.Sprintf("%d", observedAt.UnixNano())
}
