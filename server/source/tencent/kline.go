package tencent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

const maxDailyKlineRows = 1500

type klineResponse struct {
	Code int    `json:"code"`
	Msg  string `json:"msg"`
	Data map[string]struct {
		QFQDay [][]json.RawMessage `json:"qfqday"`
	} `json:"data"`
}

// FetchKlineDaily fetches forward-adjusted daily bars from Tencent.
func (s *Source) FetchKlineDaily(ctx context.Context, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	symbol, err := toTencentSymbol(tsCode)
	if err != nil {
		return nil, err
	}
	param := fmt.Sprintf("%s,day,,,%d,qfq", symbol, estimateDailyLimit(start, end))
	path := "/appstock/app/fqkline/get?param=" + url.QueryEscape(param)
	body, err := s.client.getKline(ctx, path)
	if err != nil {
		return nil, err
	}
	rows, err := parseKlineDaily(body, symbol, normalizeTSCode(tsCode), start, end)
	if err != nil {
		return nil, err
	}
	s.log.Info("tencent FetchKlineDaily ok",
		zap.String("ts_code", normalizeTSCode(tsCode)),
		zap.Int("rows", len(rows)),
	)
	return rows, nil
}

func estimateDailyLimit(start, end time.Time) int {
	if start.IsZero() || end.IsZero() || end.Before(start) {
		return maxDailyKlineRows
	}
	days := int(dateOnly(end).Sub(dateOnly(start)).Hours()/24) + 1 + 10
	if days <= 0 || days > maxDailyKlineRows {
		return maxDailyKlineRows
	}
	return days
}

func parseKlineDaily(body []byte, symbol, tsCode string, start, end time.Time) ([]model.KlineDaily, error) {
	var resp klineResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, source.Wrap("tencent:kline:decode", source.ErrInvalidResponse)
	}
	if resp.Code != 0 {
		return nil, source.Wrap("tencent:kline:non-zero-code", source.ErrInvalidResponse)
	}
	data, ok := resp.Data[symbol]
	if !ok {
		return nil, source.Wrap("tencent:kline:missing-symbol", source.ErrInvalidResponse)
	}
	if len(data.QFQDay) == 0 {
		return nil, source.Wrap("tencent:kline:empty", source.ErrNoData)
	}

	all := make([]model.KlineDaily, 0, len(data.QFQDay))
	for _, fields := range data.QFQDay {
		if len(fields) < 6 {
			continue
		}
		values := make([]string, 6)
		valid := true
		for i := range values {
			if err := json.Unmarshal(fields[i], &values[i]); err != nil {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		tradeDate, err := time.Parse("2006-01-02", values[0])
		if err != nil {
			continue
		}
		open := decimalFromString(values[1])
		closePrice := decimalFromString(values[2])
		high := decimalFromString(values[3])
		low := decimalFromString(values[4])
		vol := decimalFromString(values[5])
		if !open.Valid || !closePrice.Valid || !high.Valid || !low.Valid || !vol.Valid {
			continue
		}
		all = append(all, model.KlineDaily{
			TSCode:    tsCode,
			TradeDate: tradeDate,
			Open:      open,
			Close:     closePrice,
			High:      high,
			Low:       low,
			Vol:       vol,
		})
	}
	if len(all) == 0 {
		return nil, source.Wrap("tencent:kline:all-rows-malformed", source.ErrInvalidResponse)
	}

	sort.Slice(all, func(i, j int) bool { return all[i].TradeDate.Before(all[j].TradeDate) })
	for i := 1; i < len(all); i++ {
		previous := all[i-1].Close.Decimal
		if previous.IsZero() {
			continue
		}
		changePct := all[i].Close.Decimal.Sub(previous).
			Div(previous).
			Mul(decimal.NewFromInt(100)).
			Round(4)
		all[i].ChangePct = decimal.NewNullDecimal(changePct)
	}

	startDate := dateOnly(start)
	endDate := dateOnly(end)
	filtered := make([]model.KlineDaily, 0, len(all))
	for _, row := range all {
		day := dateOnly(row.TradeDate)
		if !start.IsZero() && day.Before(startDate) {
			continue
		}
		if !end.IsZero() && day.After(endDate) {
			continue
		}
		filtered = append(filtered, row)
	}
	if len(filtered) == 0 {
		return nil, source.Wrap("tencent:kline:outside-range", source.ErrNoData)
	}
	return filtered, nil
}

func normalizeTSCode(tsCode string) string {
	return strings.ToUpper(strings.TrimSpace(tsCode))
}

func dateOnly(value time.Time) time.Time {
	if value.IsZero() {
		return time.Time{}
	}
	return time.Date(value.Year(), value.Month(), value.Day(), 0, 0, 0, 0, time.UTC)
}
