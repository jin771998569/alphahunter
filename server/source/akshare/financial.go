package akshare

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/shopspring/decimal"

	"alphahunter/model"
	"alphahunter/source"
)

// financialEndpointBase 对应官方 AkShare 三大报表适配器使用的东方财富公开接口。
// 使用变量而不是常量，便于离线测试时指向 httptest 服务。
var financialEndpointBase = "https://emweb.securities.eastmoney.com/PC_HSF10/NewFinanceAnalysis"

var companyTypePattern = regexp.MustCompile(`(?i)id=["']hidctype["'][^>]*value=["']([^"']+)["']`)
var companyTypePatternReversed = regexp.MustCompile(`(?i)value=["']([^"']+)["'][^>]*id=["']hidctype["']`)

var balanceAliases = map[string][]string{
	"total_assets":  {"TOTAL_ASSETS", "TOTAL_ASSET"},
	"total_liab":    {"TOTAL_LIABILITIES", "TOTAL_LIABILITY", "TOTAL_LIAB"},
	"total_equity":  {"TOTAL_EQUITY", "TOTAL_HOLDER_EQUITY"},
	"equity_parent": {"TOTAL_PARENT_EQUITY", "TOTAL_HOLDER_EQUITY_PARENT"},
	"debt_ratio":    {"DEBT_TO_ASSETS", "ASSET_LIAB_RATIO", "DEBT_RATIO"},
}

var incomeAliases = map[string][]string{
	"total_revenue": {"TOTAL_OPERATE_INCOME", "TOTAL_OPERATING_INCOME", "TOTAL_REVENUE"},
	"revenue":       {"OPERATE_INCOME", "OPERATING_INCOME", "REVENUE"},
	"op_cost":       {"OPERATE_COST", "OPERATING_COST", "OP_COST"},
	"op_profit":     {"OPERATE_PROFIT", "OPERATING_PROFIT", "OP_PROFIT"},
	"total_profit":  {"TOTAL_PROFIT"},
	"net_profit":    {"NETPROFIT", "NET_PROFIT"},
	"np_parent":     {"NETPROFIT_PARENT_COMPANY", "NETPROFIT_PARENT", "NP_PARENT"},
	"np_parent_yoy": {"NETPROFIT_PARENT_COMPANY_YOY", "NETPROFIT_YOY", "NP_PARENT_YOY"},
	"eps":           {"BASIC_EPS", "EPS"},
}

var cashflowAliases = map[string][]string{
	"cfo": {"NETCASH_OPERATE", "NET_CASH_OPERATE", "NETCASH_OPERATING", "CFO"},
	"cfi": {"NETCASH_INVEST", "NET_CASH_INVEST", "NETCASH_INVESTING", "CFI"},
	"cff": {"NETCASH_FINANCE", "NET_CASH_FINANCE", "NETCASH_FINANCING", "CFF"},
}

// FetchFinancialBalance 获取指定股票和报告期的资产负债表。
func (s *Source) FetchFinancialBalance(ctx context.Context, code string, period time.Time) ([]model.FinancialBalance, error) {
	rows, err := s.fetchFinancialReportRows(ctx, code, period, "zcfzb")
	if err != nil {
		return nil, err
	}
	return parseAkBalanceRows(code, period, rows)
}

// FetchFinancialIncome 获取指定股票和报告期的利润表。
func (s *Source) FetchFinancialIncome(ctx context.Context, code string, period time.Time) ([]model.FinancialIncome, error) {
	rows, err := s.fetchFinancialReportRows(ctx, code, period, "lrb")
	if err != nil {
		return nil, err
	}
	return parseAkIncomeRows(code, period, rows)
}

// FetchFinancialCashflow 获取指定股票和报告期的现金流量表。
func (s *Source) FetchFinancialCashflow(ctx context.Context, code string, period time.Time) ([]model.FinancialCashflow, error) {
	rows, err := s.fetchFinancialReportRows(ctx, code, period, "xjllb")
	if err != nil {
		return nil, err
	}
	return parseAkCashflowRows(code, period, rows)
}

// fetchFinancialReportRows 先获取报告日期，再请求目标报告的详细字段。
func (s *Source) fetchFinancialReportRows(ctx context.Context, code string, period time.Time, report string) ([]map[string]any, error) {
	if code == "" || period.IsZero() {
		return nil, source.Wrap("financial report invalid request", source.ErrBadRequest)
	}
	symbol := financialSymbol(code)
	companyType, err := s.fetchCompanyType(ctx, symbol)
	if err != nil {
		return nil, err
	}

	datePath := financialEndpointBase + "/" + report + "DateAjaxNew?" + financialQuery(map[string]string{
		"companyType":    companyType,
		"reportDateType": "0",
		"code":           symbol,
	})
	dateRows, err := s.getFinancialRows(ctx, datePath)
	if err != nil {
		return nil, err
	}
	if !hasFinancialReportDate(dateRows, period) {
		return nil, source.Wrap("financial report date not found", source.ErrNoData)
	}

	detailPath := financialEndpointBase + "/" + report + "AjaxNew?" + financialQuery(map[string]string{
		"companyType":    companyType,
		"reportDateType": "0",
		"reportType":     "1",
		"dates":          period.Format("2006-01-02"),
		"code":           symbol,
	})
	return s.getFinancialRows(ctx, detailPath)
}

// fetchCompanyType 从东方财富页面提取公司类型，供后续报表接口使用。
func (s *Source) fetchCompanyType(ctx context.Context, symbol string) (string, error) {
	path := financialEndpointBase + "/Index?" + financialQuery(map[string]string{
		"type": "web",
		"code": strings.ToLower(symbol),
	})
	body, err := s.client.GetURL(ctx, path)
	if err != nil {
		return "", err
	}
	match := companyTypePattern.FindSubmatch(body)
	if len(match) == 0 {
		match = companyTypePatternReversed.FindSubmatch(body)
	}
	if len(match) < 2 || strings.TrimSpace(string(match[1])) == "" {
		return "", source.Wrap("financial company type missing", source.ErrInvalidResponse)
	}
	return strings.TrimSpace(string(match[1])), nil
}

// getFinancialRows 解码东方财富返回的 data 数组，并统一处理空响应。
func (s *Source) getFinancialRows(ctx context.Context, endpoint string) ([]map[string]any, error) {
	body, err := s.client.GetURL(ctx, endpoint)
	if err != nil {
		return nil, err
	}
	var response struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return nil, source.Wrap("financial response decode", source.ErrInvalidResponse)
	}
	if len(response.Data) == 0 {
		return nil, source.Wrap("financial response empty", source.ErrNoData)
	}
	return response.Data, nil
}

func hasFinancialReportDate(rows []map[string]any, wanted time.Time) bool {
	for _, row := range rows {
		parsed, err := parseFinancialDate(firstValue(row, "REPORT_DATE", "REPORTDATE", "statDate", "STAT_DATE"))
		if err == nil && parsed.Format("2006-01-02") == wanted.Format("2006-01-02") {
			return true
		}
	}
	return false
}

func financialSymbol(code string) string {
	normalized := strings.ToUpper(strings.TrimSpace(code))
	if parts := strings.SplitN(normalized, ".", 2); len(parts) == 2 {
		return parts[1] + parts[0]
	}
	return normalized
}

func financialQuery(values map[string]string) string {
	query := url.Values{}
	for key, value := range values {
		query.Set(key, value)
	}
	return query.Encode()
}

// parseAkBalanceRows 将资产负债表原始字段映射为项目模型。
func parseAkBalanceRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialBalance, error) {
	row, err := selectAkReportRow(code, period, rows)
	if err != nil {
		return nil, err
	}
	return []model.FinancialBalance{{
		TSCode:       code,
		ReportDate:   period,
		TotalAssets:  decimalFor(row, balanceAliases["total_assets"]),
		TotalLiab:    decimalFor(row, balanceAliases["total_liab"]),
		TotalEquity:  decimalFor(row, balanceAliases["total_equity"]),
		EquityParent: decimalFor(row, balanceAliases["equity_parent"]),
		DebtRatio:    decimalFor(row, balanceAliases["debt_ratio"]),
	}}, nil
}

// parseAkIncomeRows 将利润表原始字段映射为项目模型。
func parseAkIncomeRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialIncome, error) {
	row, err := selectAkReportRow(code, period, rows)
	if err != nil {
		return nil, err
	}
	return []model.FinancialIncome{{
		TSCode:       code,
		ReportDate:   period,
		TotalRevenue: decimalFor(row, incomeAliases["total_revenue"]),
		Revenue:      decimalFor(row, incomeAliases["revenue"]),
		OpCost:       decimalFor(row, incomeAliases["op_cost"]),
		OpProfit:     decimalFor(row, incomeAliases["op_profit"]),
		TotalProfit:  decimalFor(row, incomeAliases["total_profit"]),
		NetProfit:    decimalFor(row, incomeAliases["net_profit"]),
		NPParent:     decimalFor(row, incomeAliases["np_parent"]),
		NPParentYoY:  decimalFor(row, incomeAliases["np_parent_yoy"]),
		EPS:          decimalFor(row, incomeAliases["eps"]),
	}}, nil
}

// parseAkCashflowRows 将现金流量表原始字段映射为项目模型。
func parseAkCashflowRows(code string, period time.Time, rows []map[string]any) ([]model.FinancialCashflow, error) {
	row, err := selectAkReportRow(code, period, rows)
	if err != nil {
		return nil, err
	}
	return []model.FinancialCashflow{{
		TSCode:     code,
		ReportDate: period,
		CFO:        decimalFor(row, cashflowAliases["cfo"]),
		CFI:        decimalFor(row, cashflowAliases["cfi"]),
		CFF:        decimalFor(row, cashflowAliases["cff"]),
	}}, nil
}

// selectAkReportRow 选择股票代码和报告日期都精确匹配且字段最完整的记录。
func selectAkReportRow(code string, period time.Time, rows []map[string]any) (map[string]any, error) {
	if code == "" || period.IsZero() {
		return nil, source.Wrap("financial report missing key", source.ErrInvalidResponse)
	}
	wantedCode := normalizeFinancialCode(code)
	wantedDate := period.Format("2006-01-02")
	var selected map[string]any
	bestScore := -1
	malformed := false
	for _, row := range rows {
		rowCode := normalizeFinancialCode(firstString(row, "TS_CODE", "SECUCODE", "SECURITY_CODE", "code"))
		rowDate, err := parseFinancialDate(firstValue(row, "REPORT_DATE", "REPORTDATE", "statDate", "STAT_DATE"))
		if err != nil || rowCode == "" {
			malformed = true
			continue
		}
		if rowCode != wantedCode || rowDate.Format("2006-01-02") != wantedDate {
			continue
		}
		score := validValueCount(row)
		if selected == nil || score > bestScore {
			selected = row
			bestScore = score
		}
	}
	if selected == nil {
		if malformed {
			return nil, source.Wrap("financial report missing key", source.ErrInvalidResponse)
		}
		return nil, source.Wrap("financial report not found", source.ErrNoData)
	}
	return selected, nil
}

func normalizeFinancialCode(value string) string {
	value = strings.ToUpper(strings.TrimSpace(value))
	value = strings.ReplaceAll(value, " ", "")
	if strings.Contains(value, ".") {
		parts := strings.SplitN(value, ".", 2)
		if len(parts) == 2 && len(parts[0]) == 2 {
			return parts[1] + "." + parts[0]
		}
		return value
	}
	return value
}

func parseFinancialDecimal(value any) decimal.NullDecimal {
	raw := strings.TrimSpace(stringFromFinancialAny(value))
	raw = strings.ReplaceAll(raw, ",", "")
	if raw == "" || raw == "-" || raw == "--" || strings.EqualFold(raw, "N/A") || strings.EqualFold(raw, "NULL") {
		return decimal.NullDecimal{}
	}
	parsed, err := decimal.NewFromString(raw)
	if err != nil {
		return decimal.NullDecimal{}
	}
	return decimal.NewNullDecimal(parsed)
}

func parseFinancialDate(value any) (time.Time, error) {
	if t, ok := value.(time.Time); ok {
		return t, nil
	}
	raw := strings.TrimSpace(stringFromFinancialAny(value))
	for _, layout := range []string{"2006-01-02", "2006/01/02", "2006-01-02 15:04:05"} {
		if parsed, err := time.Parse(layout, raw); err == nil {
			return parsed, nil
		}
	}
	return time.Time{}, fmt.Errorf("invalid financial date %q", raw)
}

func decimalFor(row map[string]any, aliases []string) decimal.NullDecimal {
	return parseFinancialDecimal(firstValue(row, aliases...))
}

func firstValue(row map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := row[key]; ok {
			return value
		}
	}
	return nil
}

func firstString(row map[string]any, keys ...string) string {
	return stringFromFinancialAny(firstValue(row, keys...))
}

func stringFromFinancialAny(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return fmt.Sprintf("%g", typed)
	case float32:
		return fmt.Sprintf("%g", typed)
	case int:
		return fmt.Sprintf("%d", typed)
	case int64:
		return fmt.Sprintf("%d", typed)
	default:
		return fmt.Sprintf("%v", typed)
	}
}

func validValueCount(row map[string]any) int {
	count := 0
	for _, value := range row {
		raw := strings.TrimSpace(stringFromFinancialAny(value))
		if raw != "" && raw != "-" && raw != "--" && !strings.EqualFold(raw, "N/A") && !strings.EqualFold(raw, "NULL") {
			count++
		}
	}
	return count
}
