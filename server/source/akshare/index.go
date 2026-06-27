package akshare

import (
	"context"
	"database/sql"
	"fmt"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Index catalog source: eastmoney push2 clist with `s:2` filter
// (section=2 = "指数" across SH + SZ).
//
// The Python akshare `index_stock_info` wrapper hits a similar URL.
// We re-implement directly so the Go server stays pure Go.
//
// Endpoint:
//   GET https://80.push2.eastmoney.com/api/qt/clist/get
//     ?pn=1&pz=500&po=1&np=1&fltt=2&invt=2&fid=f3
//     &fs=m:1+s:2,m:0+s:2
//     &fields=f12,f13,f14
//
// Response is the same clist shape used by FetchStockList (rc/rt/data
// with diff array).
//
// Note on f-codes here:
//   f12 = index symbol (6 digits, e.g. "000300")
//   f13 = market code (1 = SH, 0 = SZ)
//   f14 = index name (Chinese)
//
// We only ask for f12/f13/f14 (plus f3 for sorting). Publisher /
// category / list_date are not reliably available from clist, so
// they stay sql.NullString / sql.NullTime in the model.

// indexListFields is the field set we ask eastmoney for.
const indexListFields = "f12,f13,f14"

// indexListPath returns the URL for one page of the index list.
//
// We filter on:
//   m:1+s:2  (SH indices)
//   m:0+s:2  (SZ indices)
//
// m:0+s:33 (SZ 行业指数) and m:1+s:33 (SH 行业指数) are intentionally
// excluded — those are industry sub-indices, not the basic catalog.
// Industry goes through FetchIndustryList instead.
func indexListPath(page, pageSize int) string {
	return fmt.Sprintf(
		"/api/qt/clist/get?pn=%d&pz=%d&po=1&np=1&fltt=2&invt=2&fid=f3"+
			"&fs=m:1+s:2,m:0+s:2"+
			"&fields=%s",
		page, pageSize, indexListFields,
	)
}

// FetchIndexList implements Source.FetchIndexList by paginating through
// eastmoney's index clist endpoint.
//
// Typical response: ~200-300 rows total (mainland indices only).
// We pull up to 1000 per page to cover any future additions, with
// a 5-page safety bail.
func (s *Source) FetchIndexList(ctx context.Context) ([]model.IndexBasic, error) {
	const pageSize = 1000
	out := make([]model.IndexBasic, 0, 300)

	for page := 1; ; page++ {
		body, err := s.client.Get(ctx, indexListPath(page, pageSize))
		if err != nil {
			return nil, err
		}

		// Same shape as FetchStockList (eastmoneyClistResp).
		var resp eastmoneyClistResp
		if err := jsonDecode(body, &resp); err != nil {
			return nil, err
		}
		if resp.RC != 0 || resp.Data == nil {
			return nil, source.Wrap("FetchIndexList:non-zero-rc", source.ErrInvalidResponse)
		}

		for _, row := range resp.Data.Diff {
			idx, ok := mapIndexRow(row)
			if !ok {
				continue
			}
			out = append(out, idx)
		}

		if len(resp.Data.Diff) < pageSize || (resp.Data.Total > 0 && len(out) >= resp.Data.Total) {
			break
		}
		if page >= 5 {
			s.log.Warn("index list pagination bail (5 pages)", zap.Int("rows", len(out)))
			break
		}
	}

	if len(out) == 0 {
		return nil, source.Wrap("FetchIndexList:empty", source.ErrNoData)
	}

	s.log.Info("akshare FetchIndexList ok", zap.Int("count", len(out)))
	return out, nil
}

// mapIndexRow decodes one eastmoney clist row into model.IndexBasic.
//
// Required fields: f12 (symbol) and f14 (name). f13 (market) is
// optional but we extract it to build the ts_code suffix.
func mapIndexRow(row map[string]any) (model.IndexBasic, bool) {
	sym, ok := row["f12"].(string)
	if !ok || sym == "" {
		return model.IndexBasic{}, false
	}
	name, _ := row["f14"].(string)
	if name == "" {
		return model.IndexBasic{}, false
	}

	mktCode, _ := row["f13"].(float64) // JSON numbers decode as float64
	market := marketFromCode(int(mktCode))
	tsCode := sym + "." + market

	return model.IndexBasic{
		TSCode:   tsCode,
		Name:     name,
		Market:   sql.NullString{String: market, Valid: true},
		IsActive: 1,
		// Publisher, Category, ListDate: left as zero-value (NULL).
		// Clist doesn't expose these reliably; enrichment job
		// (Phase G5+) can fill them in.
	}, true
}
