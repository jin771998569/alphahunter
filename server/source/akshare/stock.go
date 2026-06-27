package akshare

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// eastmoneyClistResp is the JSON shape returned by:
//   /api/qt/clist/get?...
//
// Fields use eastmoney's f-codes (f12 / f13 / f14 / f3 etc.) rather
// than named JSON keys. We decode into a map[string]any so unknown
// fields don't break parsing.
type eastmoneyClistResp struct {
	RC   int    `json:"rc"`   // 0 == ok
	RT   int    `json:"rt"`   // request type code
	Data *struct {
		Total int                       `json:"total"`
		Diff  []map[string]any          `json:"diff"`
	} `json:"data"`
}

// stockListPath returns the URL path for the A-share stock list.
//
// fs covers all A-share markets:
//   m:0+t:6,m:0+t:80     = Shenzhen main + SMEB
//   m:1+t:2,m:1+t:23     = Shanghai main + STAR
//   m:0+t:81             = Beijing Stock Exchange (BJ)
//
// fields picks only what we need (more would waste bandwidth):
//   f12 = symbol (e.g. "000001")
//   f13 = market code (0=SZ, 1=SH, 2=BJ)
//   f14 = name (Chinese)
//   f3  = latest price
func stockListPath(page, pageSize int) string {
	return fmt.Sprintf(
		"/api/qt/clist/get?pn=%d&pz=%d&po=1&np=1&fltt=2&invt=2&fid=f3"+
			"&fs=m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81"+
			"&fields=f12,f13,f14,f3",
		page, pageSize,
	)
}

// FetchStockList implements Source.FetchStockList via eastmoney clist.
//
// Paginates through all results (typically ~5400 stocks including BJ).
// Currently no caching — repeated calls re-fetch. Cache layer is a later
// concern (jobs/ layer will sync into MySQL on a schedule).
func (s *Source) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	const pageSize = 5000 // page size; eastmoney accepts up to ~10000
	out := make([]model.Stock, 0, 5500)

	for page := 1; ; page++ {
		body, err := s.client.Get(ctx, stockListPath(page, pageSize))
		if err != nil {
			return nil, err
		}

		var resp eastmoneyClistResp
		if err := jsonDecode(body, &resp); err != nil {
			return nil, err
		}
		if resp.RC != 0 || resp.Data == nil {
			s.log.Warn("eastmoney clist non-zero rc",
				zap.Int("rc", resp.RC),
				zap.Int("page", page),
			)
			return nil, source.Wrap("non-zero-rc", source.ErrInvalidResponse)
		}

		for _, row := range resp.Data.Diff {
			stock, ok := mapStockRow(row)
			if !ok {
				continue
			}
			out = append(out, stock)
		}

		// Last page when we've returned fewer than requested, or total reached.
		if len(resp.Data.Diff) < pageSize || (resp.Data.Total > 0 && len(out) >= resp.Data.Total) {
			break
		}
		// Safety: bail after 10 pages (50000 stocks) to avoid infinite loops.
		if page >= 10 {
			s.log.Warn("stock list pagination bail (10 pages)", zap.Int("rows", len(out)))
			break
		}
	}

	if len(out) == 0 {
		return nil, source.Wrap("empty-list", source.ErrNoData)
	}
	s.log.Info("akshare FetchStockList ok", zap.Int("count", len(out)))
	return out, nil
}

// mapStockRow converts one eastmoney clist row into model.Stock.
//
// Field semantics:
//   f12 -> symbol (e.g. "000001")
//   f13 -> market code: 0 = SZ, 1 = SH, 2 = BJ
//   f14 -> name (Chinese)
//   f3  -> latest price (decimal)
//
// Returns ok=false if essential fields (f12 or f14) are missing.
func mapStockRow(row map[string]any) (model.Stock, bool) {
	sym, ok := row["f12"].(string)
	if !ok || sym == "" {
		return model.Stock{}, false
	}
	name, _ := row["f14"].(string)
	if name == "" {
		return model.Stock{}, false
	}

	marketCode, _ := row["f13"].(float64) // JSON numbers decode as float64
	market := marketFromCode(int(marketCode))

	// ts_code: 600000.SH, 000001.SZ, 830799.BJ
	tsCode := sym + "." + market

	price := decimalFromAny(row["f3"])

	now := time.Now()
	return model.Stock{
		TSCode:    tsCode,
		Symbol:    sym,
		Name:      name,
		Market:    market,
		IsActive:  1, // eastmoney clist includes delisted stocks; refine later
		CreatedAt: now,
		UpdatedAt: now,
		// Extra: store price so callers can see it without a separate quote call.
		Extra: marshalExtra(map[string]any{
			"latest_price": price,
		}),
	}, true
}

// marketFromCode maps eastmoney's f13 integer to our market string.
func marketFromCode(code int) string {
	switch code {
	case 1:
		return "SH"
	case 2:
		return "BJ"
	default:
		return "SZ"
	}
}

// decimalFromAny extracts a numeric value from JSON as a decimal-friendly
// string. We don't import shopspring here directly to keep imports tight;
// returns "" if the value is missing / not numeric.
func decimalFromAny(v any) string {
	switch x := v.(type) {
	case float64:
		return strconv.FormatFloat(x, 'f', -1, 64)
	case string:
		return x
	case nil:
		return ""
	default:
		return fmt.Sprintf("%v", x)
	}
}