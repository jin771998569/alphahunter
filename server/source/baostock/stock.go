package baostock

import (
	"fmt"
	"strings"
	"time"

	"alphahunter/model"
)

func mapStockRow(row []string) (model.Stock, error) {
	if len(row) < 2 || strings.TrimSpace(row[0]) == "" || strings.TrimSpace(row[1]) == "" {
		return model.Stock{}, invalidRow("stock")
	}
	tsCode, err := normalizeTSCode(row[0])
	if err != nil {
		return model.Stock{}, err
	}
	symbol := tsCode[:6]
	return model.Stock{TSCode: tsCode, Symbol: symbol, Name: strings.TrimSpace(row[1]), Market: tsCode[7:], IsActive: 1, CreatedAt: time.Now(), UpdatedAt: time.Now()}, nil
}

func mapIndustryRow(row []string) (model.Stock, error) {
	if len(row) < 4 || strings.TrimSpace(row[1]) == "" || strings.TrimSpace(row[3]) == "" {
		return model.Stock{}, invalidRow("industry")
	}
	tsCode, err := normalizeTSCode(row[1])
	if err != nil {
		return model.Stock{}, err
	}
	name := strings.TrimSpace(row[3])
	return model.Stock{TSCode: tsCode, Symbol: tsCode[:6], Name: strings.TrimSpace(row[2]), Market: tsCode[7:], Industry: nullString(name), IndustryCode: nullString("SW1:" + name), IsActive: 1}, nil
}

func normalizeTSCode(value string) (string, error) {
	parts := strings.Split(strings.ToLower(strings.TrimSpace(value)), ".")
	if len(parts) != 2 || len(parts[1]) != 6 {
		return "", invalidRow("code")
	}
	market := map[string]string{"sh": "SH", "sz": "SZ", "bj": "BJ"}[parts[0]]
	if market == "" {
		return "", fmt.Errorf("unsupported market %q", parts[0])
	}
	return parts[1] + "." + market, nil
}
