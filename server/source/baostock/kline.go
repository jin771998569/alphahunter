package baostock

import (
	"alphahunter/model"
)

func mapDailyKlineRow(row []string) (model.KlineDaily, error) {
	if len(row) < 8 {
		return model.KlineDaily{}, invalidRow("daily kline")
	}
	date, err := parseDate(row[0])
	if err != nil {
		return model.KlineDaily{}, invalidRow("daily kline date")
	}
	tsCode, err := normalizeTSCode(row[1])
	if err != nil {
		return model.KlineDaily{}, err
	}
	open := decimalValue(row[2])
	high := decimalValue(row[3])
	low := decimalValue(row[4])
	closePrice := decimalValue(row[5])
	if !open.Valid || !high.Valid || !low.Valid || !closePrice.Valid {
		return model.KlineDaily{}, invalidRow("daily kline price")
	}
	return model.KlineDaily{TSCode: tsCode, TradeDate: date, Open: open, High: high, Low: low, Close: closePrice, Vol: decimalValue(row[6]), Amount: decimalValue(row[7])}, nil
}
