package akshare

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// eastmoneyClistResp is the JSON shape returned by:
//
//	/api/qt/clist/get?...
//
// Fields use eastmoney's f-codes (f12 / f13 / f14 / f3 etc.) rather
// than named JSON keys. We decode into a map[string]any so unknown
// fields don't break parsing.
type eastmoneyClistResp struct {
	RC   int `json:"rc"` // 0 == ok
	RT   int `json:"rt"` // request type code
	Data *struct {
		Total int              `json:"total"`
		Diff  []map[string]any `json:"diff"`
	} `json:"data"`
}

// stockListPath returns the URL path for the A-share stock list.
//
// fs covers all A-share markets:
//
//	m:0+t:6,m:0+t:80     = Shenzhen main + SMEB
//	m:1+t:2,m:1+t:23     = Shanghai main + STAR
//	m:0+t:81             = Beijing Stock Exchange (BJ)
//
// fields picks only what we need (more would waste bandwidth):
//
//	f12 = symbol (e.g. "000001")
//	f13 = market code (0=SZ, 1=SH, 2=BJ)
//	f14 = name (Chinese)
//	f3  = latest price
//	f100 = industry code
//	f101 = industry name
func stockListPath(page, pageSize int) string {
	query := url.Values{
		"pn":     {strconv.Itoa(page)},
		"pz":     {strconv.Itoa(pageSize)},
		"po":     {"1"},
		"np":     {"1"},
		"fltt":   {"2"},
		"invt":   {"2"},
		"fid":    {"f3"},
		"fs":     {"m:0+t:6,m:0+t:80,m:1+t:2,m:1+t:23,m:0+t:81+s:2048"},
		"fields": {"f12,f13,f14,f3,f100,f101"},
	}
	return "/api/qt/clist/get?" + query.Encode()
}

// FetchStockList implements Source.FetchStockList via eastmoney clist.
//
// Paginates through all results (typically ~5400 stocks including BJ).
// Currently no caching — repeated calls re-fetch. Cache layer is a later
// concern (jobs/ layer will sync into MySQL on a schedule).
func (s *Source) FetchStockList(ctx context.Context) ([]model.Stock, error) {
	// Eastmoney currently caps clist responses well below the large pz
	// values it used to accept. Keep the requested page bounded and use
	// data.total (rather than len(diff) < pz) as the completion signal.
	const pageSize = 100
	out := make([]model.Stock, 0, 5500)
	seen := make(map[string]struct{}, 5500)
	rawRows := 0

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
		if len(resp.Data.Diff) == 0 {
			if resp.Data.Total > 0 && rawRows < resp.Data.Total {
				return nil, source.Wrap("pagination-ended-before-total", source.ErrInvalidResponse)
			}
			break
		}
		rawRows += len(resp.Data.Diff)

		for _, row := range resp.Data.Diff {
			stock, ok := mapStockRow(row)
			if !ok {
				continue
			}
			if _, exists := seen[stock.TSCode]; exists {
				continue
			}
			seen[stock.TSCode] = struct{}{}
			out = append(out, stock)
		}

		// The upstream may return fewer rows than requested even when more
		// pages exist, so only data.total (raw rows, before validation and
		// deduplication) can terminate a known-size result set.
		if resp.Data.Total > 0 && rawRows >= resp.Data.Total {
			break
		}
		if resp.Data.Total == 0 && len(resp.Data.Diff) < pageSize {
			break
		}
		// Safety: enough for 50k raw rows at pageSize=100. Treat hitting
		// the guard as an error so a truncated catalog is never logged as
		// a successful full sync.
		if page >= 500 {
			return nil, source.Wrap("pagination-limit", source.ErrInvalidResponse)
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
//
//	f12 -> symbol (e.g. "000001")
//	f13 -> market code: 0 = SZ, 1 = SH, 2 = BJ
//	f14 -> name (Chinese)
//	f3  -> latest price (decimal)
//	f100 -> industry code
//	f101 -> industry name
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
	market := stockMarketFromCode(int(marketCode), sym)

	// ts_code: 600000.SH, 000001.SZ, 830799.BJ
	tsCode := sym + "." + market

	price := decimalFromAny(row["f3"])
	industryCode := stringFromAny(row["f100"])
	industryName := stringFromAny(row["f101"])

	now := time.Now()
	return model.Stock{
		TSCode:       tsCode,
		Symbol:       sym,
		Name:         name,
		Market:       market,
		Industry:     nullString(industryName),
		IndustryCode: nullString(industryCode),
		IsActive:     1, // eastmoney clist includes delisted stocks; refine later
		CreatedAt:    now,
		UpdatedAt:    now,
		// Extra: store price so callers can see it without a separate quote call.
		Extra: marshalExtra(map[string]any{
			"latest_price": price,
		}),
	}, true
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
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

// stockMarketFromCode disambiguates Eastmoney market code 0, which is
// shared by Shenzhen and Beijing instruments. Beijing-listed symbols
// use the 4/8/92 prefixes; all other code-0 stocks are Shenzhen.
func stockMarketFromCode(code int, symbol string) string {
	if code == 0 && (strings.HasPrefix(symbol, "4") ||
		strings.HasPrefix(symbol, "8") ||
		strings.HasPrefix(symbol, "92")) {
		return "BJ"
	}
	return marketFromCode(code)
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
