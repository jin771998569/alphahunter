package tencent

import (
	"context"
	"database/sql"
	"strconv"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

const quoteBatchSize = 50

// FetchQuoteRealtime fetches Tencent Level-1 snapshots in batches.
func (s *Source) FetchQuoteRealtime(ctx context.Context, tsCodes []string) ([]model.QuoteRealtime, error) {
	if len(tsCodes) == 0 {
		return nil, source.Wrap("FetchQuoteRealtime:empty", source.ErrNoData)
	}

	type requestItem struct {
		symbol string
		tsCode string
	}
	items := make([]requestItem, 0, len(tsCodes))
	for _, tsCode := range tsCodes {
		symbol, err := toTencentSymbol(tsCode)
		if err != nil {
			return nil, err
		}
		items = append(items, requestItem{symbol: symbol, tsCode: strings.ToUpper(strings.TrimSpace(tsCode))})
	}

	out := make([]model.QuoteRealtime, 0, len(items))
	var lastParseErr error
	for start := 0; start < len(items); start += quoteBatchSize {
		end := start + quoteBatchSize
		if end > len(items) {
			end = len(items)
		}
		batch := items[start:end]
		symbols := make([]string, len(batch))
		wanted := make(map[string]string, len(batch))
		for i, item := range batch {
			symbols[i] = item.symbol
			wanted[item.symbol] = item.tsCode
		}

		body, err := s.client.getQuote(ctx, "/q="+strings.Join(symbols, ","))
		if err != nil {
			return nil, err
		}
		for _, segment := range strings.Split(string(body), ";") {
			segment = strings.TrimSpace(segment)
			if segment == "" {
				continue
			}
			quote, err := parseQuoteLine(segment+";", wanted)
			if err != nil {
				lastParseErr = err
				s.log.Debug("skip malformed tencent quote", zap.Error(err))
				continue
			}
			out = append(out, quote)
		}
	}

	if len(out) == 0 {
		if lastParseErr != nil {
			return nil, lastParseErr
		}
		return nil, source.Wrap("FetchQuoteRealtime:empty", source.ErrNoData)
	}
	s.log.Info("tencent FetchQuoteRealtime ok",
		zap.Int("requested", len(tsCodes)),
		zap.Int("returned", len(out)),
	)
	return out, nil
}

func parseQuoteLine(line string, symbols map[string]string) (model.QuoteRealtime, error) {
	line = strings.TrimSpace(line)
	eq := strings.IndexByte(line, '=')
	if eq <= 2 {
		return model.QuoteRealtime{}, source.Wrap("tencent:quote:assignment", source.ErrInvalidResponse)
	}
	variable := strings.TrimSpace(line[:eq])
	symbol := strings.TrimPrefix(variable, "v_")
	tsCode, ok := symbols[symbol]
	if !ok {
		return model.QuoteRealtime{}, source.Wrap("tencent:quote:unexpected-symbol", source.ErrInvalidResponse)
	}

	payload := strings.TrimSpace(line[eq+1:])
	payload = strings.TrimSuffix(payload, ";")
	payload = strings.Trim(payload, "\"")
	fields := strings.Split(payload, "~")
	if len(fields) <= 37 || fields[2] == "" {
		return model.QuoteRealtime{}, source.Wrap("tencent:quote:short-row", source.ErrInvalidResponse)
	}
	price := decimalFromString(fields[3])
	if !price.Valid {
		return model.QuoteRealtime{}, source.Wrap("tencent:quote:missing-price", source.ErrInvalidResponse)
	}

	loc := time.FixedZone("Asia/Shanghai", 8*60*60)
	snapshotTime, err := time.ParseInLocation("20060102150405", fields[30], loc)
	if err != nil {
		return model.QuoteRealtime{}, source.Wrap("tencent:quote:bad-time", source.ErrInvalidResponse)
	}

	amount := decimalFromString(fields[37])
	if amount.Valid {
		amount = decimal.NewNullDecimal(amount.Decimal.Mul(decimal.NewFromInt(10000)))
	}

	return model.QuoteRealtime{
		TSCode:       tsCode,
		SnapshotTime: snapshotTime,
		Price:        price,
		PreClose:     decimalFromString(fields[4]),
		Open:         decimalFromString(fields[5]),
		Vol:          decimalFromString(fields[6]),
		Bid1:         decimalFromString(fields[9]),
		Bid1Vol:      int64FromString(fields[10]),
		Ask1:         decimalFromString(fields[19]),
		Ask1Vol:      int64FromString(fields[20]),
		High:         decimalFromString(fields[33]),
		Low:          decimalFromString(fields[34]),
		Amount:       amount,
	}, nil
}

func decimalFromString(value string) decimal.NullDecimal {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" {
		return decimal.NullDecimal{}
	}
	d, err := decimal.NewFromString(value)
	if err != nil {
		return decimal.NullDecimal{}
	}
	return decimal.NewNullDecimal(d)
}

func int64FromString(value string) sql.NullInt64 {
	value = strings.TrimSpace(value)
	if value == "" || value == "-" {
		return sql.NullInt64{}
	}
	v, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: v, Valid: true}
}
