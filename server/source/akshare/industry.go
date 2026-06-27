package akshare

import (
	"context"
	"database/sql"
	"fmt"

	"go.uber.org/zap"

	"alphahunter/model"
	"alphahunter/source"
)

// Industry classification source: eastmoney push2 clist with
// `m:90+t:2` filter (板块=90, 行业=2 → 申万一级行业).
//
// The Python akshare `stock_board_industry_name_em` wrapper hits
// the same URL. We re-implement directly so the Go server stays
// pure Go.
//
// Endpoint:
//   GET https://80.push2.eastmoney.com/api/qt/clist/get
//     ?pn=1&pz=500&po=1&np=1&fltt=2&invt=2&fid=f3
//     &fs=m:90+t:2
//     &fields=f12,f14
//
// Response is the same clist shape as FetchStockList.
//
// Note on f-codes:
//   f12 = industry BK code (e.g. "BK0438" for 申万一级 "银行")
//   f13 = market code (always 2 for industries — the section id, not
//         a real market; we ignore it).
//   f14 = industry name (Chinese)
//
// Scope: this returns **申万一级** industries only (~31 rows). The
// full 申万 / 中证 classification tree (level 1-3) would require
// per-parent drill-down calls and is out of scope for Phase G4.1.
// All returned rows have level=1 and parent_code=NULL; a later
// enrichment job can fill in the rest of the tree from
// `stock_board_industry_cons_em`.
//
// We don't try to attach stocks here — that belongs to the
// industry-stocks link table (Phase G7+).

// industryListFields is what we ask eastmoney for.
const industryListFields = "f12,f14"

// industryListPath returns the URL for the 申万 industry clist.
//
// `m:90+t:2` selects the "industry" (板块) namespace; combined with
// the default filter this gives the 31 申万一级 industries.
//
// pz is generous (~200) because eastmoney's BK universe has been
// growing slowly; we want a single round-trip if possible.
func industryListPath(page, pageSize int) string {
	return fmt.Sprintf(
		"/api/qt/clist/get?pn=%d&pz=%d&po=1&np=1&fltt=2&invt=2&fid=f3"+
			"&fs=m:90+t:2"+
			"&fields=%s",
		page, pageSize, industryListFields,
	)
}

// FetchIndustryList implements Source.FetchIndustryList by paginating
// through eastmoney's industry clist endpoint.
//
// Returns ~31 申万一级 industries. Pagination is mostly defensive —
// a single page covers the whole list — but we keep the loop in case
// eastmoney adds more sections later.
func (s *Source) FetchIndustryList(ctx context.Context) ([]model.Industry, error) {
	const pageSize = 200
	out := make([]model.Industry, 0, 40)

	for page := 1; ; page++ {
		body, err := s.client.Get(ctx, industryListPath(page, pageSize))
		if err != nil {
			return nil, err
		}

		// Same clist shape as FetchStockList / FetchIndexList.
		var resp eastmoneyClistResp
		if err := jsonDecode(body, &resp); err != nil {
			return nil, err
		}
		if resp.RC != 0 || resp.Data == nil {
			return nil, source.Wrap("FetchIndustryList:non-zero-rc", source.ErrInvalidResponse)
		}

		for _, row := range resp.Data.Diff {
			ind, ok := mapIndustryRow(row)
			if !ok {
				continue
			}
			out = append(out, ind)
		}

		if len(resp.Data.Diff) < pageSize || (resp.Data.Total > 0 && len(out) >= resp.Data.Total) {
			break
		}
		if page >= 5 {
			s.log.Warn("industry list pagination bail (5 pages)", zap.Int("rows", len(out)))
			break
		}
	}

	if len(out) == 0 {
		return nil, source.Wrap("FetchIndustryList:empty", source.ErrNoData)
	}

	s.log.Info("akshare FetchIndustryList ok", zap.Int("count", len(out)))
	return out, nil
}

// mapIndustryRow decodes one eastmoney clist row into model.Industry.
//
// All rows from this endpoint are level 1 (top-level 申万 industries),
// so level=1 and parent_code=NULL for every result.
func mapIndustryRow(row map[string]any) (model.Industry, bool) {
	code, ok := row["f12"].(string)
	if !ok || code == "" {
		return model.Industry{}, false
	}
	name, _ := row["f14"].(string)
	if name == "" {
		return model.Industry{}, false
	}

	return model.Industry{
		Code:       code,
		Name:       name,
		Level:      1,
		ParentCode: sql.NullString{}, // level-1 row, no parent
	}, true
}
