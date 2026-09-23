package baostock

import (
	"context"
	"errors"
	"strings"
	"time"

	sdk "github.com/millken/baostock"
	"github.com/shopspring/decimal"

	"alphahunter/model"
	"alphahunter/source"
)

// FetchFinancialIndicator 获取并合并 BaoStock 的季度盈利、偿债和杜邦指标。
func (s *Source) FetchFinancialIndicator(ctx context.Context, tsCode string, period time.Time) ([]model.FinancialIndicator, error) {
	if tsCode == "" || period.IsZero() {
		return nil, source.Wrap("FetchFinancialIndicator invalid request", source.ErrBadRequest)
	}
	req := &sdk.QuarterlyDataRequest{
		Code:    normalizeCode(tsCode),
		Year:    period.Year(),
		Quarter: (int(period.Month())-1)/3 + 1,
	}
	var profit, balance, dupont *sdk.QuarterlyDataResponse
	err := s.withSession(ctx, func() error {
		var err error
		profit, err = s.client.QueryProfitData(ctx, req)
		if err != nil && !errorsIsNoData(err) {
			return err
		}
		profitErr := err

		balance, err = s.client.QueryBalanceData(ctx, req)
		if err != nil && !errorsIsNoData(err) {
			return err
		}
		balanceErr := err

		dupont, err = s.client.QueryDupontData(ctx, req)
		if err != nil && !errorsIsNoData(err) {
			return err
		}
		dupontErr := err
		if profit == nil && balance == nil && dupont == nil && profitErr != nil && balanceErr != nil && dupontErr != nil {
			return errors.New("no data")
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return mergeBaoIndicatorRows(tsCode, period, profit, balance, dupont)
}

// mergeBaoIndicatorRows 将多个季度查询结果合并成一条财务指标记录。
func mergeBaoIndicatorRows(code string, period time.Time, profit, balance, dupont *sdk.QuarterlyDataResponse) ([]model.FinancialIndicator, error) {
	merged := make(map[string]string)
	for _, response := range []*sdk.QuarterlyDataResponse{profit, balance, dupont} {
		if response == nil {
			continue
		}
		row, err := mapBaoQuarterlyRow(response, period)
		if err != nil {
			if errors.Is(err, source.ErrNoData) {
				continue
			}
			return nil, err
		}
		for key, value := range row {
			if value != "" {
				merged[key] = value
			}
		}
	}
	if len(merged) == 0 {
		return nil, source.Wrap("baostock financial indicators empty", source.ErrNoData)
	}
	row := model.FinancialIndicator{
		TSCode:       code,
		ReportDate:   period,
		ROE:          parseBaoDecimal(firstBaoValue(merged, "roeAvg", "dupontROE")),
		NetMargin:    parseBaoDecimal(merged["npmargin"]),
		GrossMargin:  parseBaoDecimal(merged["gpmargin"]),
		DebtRatio:    parseBaoDecimal(merged["liabilitytoasset"]),
		CurrentRatio: parseBaoDecimal(merged["currentratio"]),
	}
	if !row.ROE.Valid && !row.NetMargin.Valid && !row.GrossMargin.Valid && !row.DebtRatio.Valid && !row.CurrentRatio.Valid {
		return nil, source.Wrap("baostock financial indicators empty", source.ErrNoData)
	}
	return []model.FinancialIndicator{row}, nil
}

// mapBaoQuarterlyRow 按字段名读取季度响应，避免依赖 SDK 返回列顺序。
func mapBaoQuarterlyRow(response *sdk.QuarterlyDataResponse, period time.Time) (map[string]string, error) {
	if response == nil || len(response.Fields) == 0 || len(response.Data) == 0 {
		return nil, source.Wrap("baostock quarterly response empty", source.ErrNoData)
	}
	indexes := make(map[string]int, len(response.Fields))
	for index, field := range response.Fields {
		indexes[strings.ToLower(strings.TrimSpace(field))] = index
	}
	codeIndex, codeOK := indexes["code"]
	dateIndex, dateOK := indexes["statdate"]
	if !codeOK || !dateOK {
		return nil, source.Wrap("baostock quarterly response missing key", source.ErrInvalidResponse)
	}
	for _, values := range response.Data {
		if codeIndex >= len(values) || dateIndex >= len(values) {
			continue
		}
		date, err := time.Parse("2006-01-02", strings.TrimSpace(values[dateIndex]))
		if err != nil || !date.Equal(period) {
			continue
		}
		row := make(map[string]string, len(indexes))
		for field, index := range indexes {
			if index < len(values) {
				row[field] = strings.TrimSpace(values[index])
			}
		}
		return row, nil
	}
	return nil, source.Wrap("baostock quarterly report not found", source.ErrNoData)
}

func firstBaoValue(row map[string]string, keys ...string) string {
	for _, key := range keys {
		if value := row[strings.ToLower(key)]; value != "" {
			return value
		}
	}
	return ""
}

func parseBaoDecimal(value string) decimal.NullDecimal {
	value = strings.TrimSpace(strings.ReplaceAll(value, ",", ""))
	if value == "" || value == "-" || value == "--" || strings.EqualFold(value, "N/A") {
		return decimal.NullDecimal{}
	}
	parsed, err := decimal.NewFromString(value)
	if err != nil {
		return decimal.NullDecimal{}
	}
	return decimal.NewNullDecimal(parsed)
}
