package v1

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"go.uber.org/zap"

	"alphahunter/global"
	"alphahunter/model"
	"alphahunter/service"
)

// ChipDistributionResponse is the payload of GET /api/v1/chip/:ts_code.
//
// Shape mirrors what the StockDetailView 筹码图 (G16.4) consumes:
// headline metrics at the top level so the UI can render the
// summary card without parsing the full bins array, and the
// complete bins array on the wire for the chart itself.
//
// Cached signals whether the value came from the persisted cache
// (true) or was computed on demand (false). The UI may use it to
// label the row as "fresh" vs "stale" — though staleness is
// bounded to one session by the G16.3 nightly job, not by the
// cached flag.
type ChipDistributionResponse struct {
	TSCode       string               `json:"ts_code"`
	AsOf         string               `json:"as_of"`
	CurrentPrice *float64             `json:"current_price,omitempty"`
	AvgCost      *float64             `json:"avg_cost,omitempty"`
	ProfitRatio  *float64             `json:"profit_ratio,omitempty"`
	MinPrice     *float64             `json:"min_price,omitempty"`
	MaxPrice     *float64             `json:"max_price,omitempty"`
	Days         int                  `json:"days"`
	BinsCount    int                  `json:"bins_count"`
	Bins         []model.ChipBinRow   `json:"bins"`
	Cached       bool                 `json:"cached"`
}

// GetChipDistributionHandler serves GET /api/v1/chip/:ts_code.
//
// Query params (all optional):
//
//	days — lookback window in trading days, default 120, clamp [30, 500]
//	bins — histogram resolution, default 80, clamp [20, 300]
//
// Behaviour: read-through cache. Tries GetLatest first; on miss,
// falls through to CalculateAndUpsert (which computes from
// kline_daily and writes the result). The `cached` flag in the
// response tells the client which path was taken.
//
// 200 — snapshot returned (cached or freshly computed)
// 400 — bad ts_code / non-integer days / non-integer bins
// 404 — no kline data for tsCode (so we can't compute either)
// 500 — DB error
// 503 — chip service not initialized
func GetChipDistributionHandler(c *gin.Context) {
	svc := mustChipSvc(c)
	if svc == nil {
		return
	}

	days, err := parseOptionalInt(c, "days", 120)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}
	bins, err := parseOptionalInt(c, "bins", 80)
	if err != nil {
		writeError(c, http.StatusBadRequest, err)
		return
	}

	row, cached, err := svc.GetOrCalculate(c.Request.Context(), service.ChipRequest{
		TSCode: c.Param("ts_code"),
		Days:   days,
		Bins:   bins,
	})
	if err != nil {
		writeChipError(c, err)
		return
	}
	c.JSON(http.StatusOK, buildChipResponse(row, cached))
}

// buildChipResponse maps a persisted ChipDistributionResult row to
// the wire shape, including parsing the JSON bins array. BinsJSON
// is stored as a column-typed JSON blob (the column name is a
// holdover from the G16.1 schema; the wire field is the parsed
// array, not the raw string).
func buildChipResponse(row *model.ChipDistributionResult, cached bool) ChipDistributionResponse {
	resp := ChipDistributionResponse{
		TSCode:    row.TSCode,
		AsOf:      row.AsOf.Format("2006-01-02"),
		Days:      row.Days,
		BinsCount: 0,
		Cached:    cached,
	}
	resp.CurrentPrice = nullDecToFloatPtr(row.CurrentPrice)
	resp.AvgCost = nullDecToFloatPtr(row.AvgCost)
	resp.ProfitRatio = nullDecToFloatPtr(row.ProfitRatio)
	resp.MinPrice = nullDecToFloatPtr(row.MinPrice)
	resp.MaxPrice = nullDecToFloatPtr(row.MaxPrice)

	// BinsJSON is stored as a JSON array of {price, ratio}. Parse it
	// here (not in the service) so the service layer can stay focused
	// on persistence; the presentation layer owns the wire shape.
	if row.BinsJSON != "" {
		var bins []model.ChipBinRow
		if err := json.Unmarshal([]byte(row.BinsJSON), &bins); err == nil {
			resp.Bins = bins
			resp.BinsCount = len(bins)
		} else {
			// BinsJSON is a column we own; a parse failure means
			// data corruption. Log and continue with an empty bins
			// array so the headline metrics still render — better
			// than a 500 that hides the rest of the snapshot.
			global.AH_LOG.Warn("chip bins_json parse failed",
				zap.String("ts_code", row.TSCode),
				zap.Time("as_of", row.AsOf),
				zap.Error(err),
			)
		}
	}
	return resp
}

// nullDecToFloatPtr turns a decimal.NullDecimal into a *float64,
// returning nil for invalid (null) values so the JSON encoder
// emits the field only when there's a real number to show. Used
// by buildChipResponse to keep the wire format clean.
func nullDecToFloatPtr(d decimal.NullDecimal) *float64 {
	if !d.Valid {
		return nil
	}
	v := d.Decimal.InexactFloat64()
	return &v
}

// mustChipSvc pulls the chip service singleton off the gin context.
// Returns nil after writing a 503 if the service is uninitialized
// (mirrors mustForecastSvc / mustMarketSvc — same pattern across
// the api/v1 handlers).
func mustChipSvc(c *gin.Context) *service.ChipService {
	if global.AH_CHIP_SVC == nil {
		writeError(c, http.StatusServiceUnavailable, errors.New("chip service not initialized"))
		return nil
	}
	return global.AH_CHIP_SVC
}

// writeChipError maps the service-layer sentinels to HTTP status
// codes. Mirrors writeForecastError / writeServiceError so every
// handler in the package returns errors in the same shape.
//
//	ErrNotFound     → 404
//	ErrBadRequest   → 400
//	everything else → 500 (with a server-side log line)
func writeChipError(c *gin.Context, err error) {
	switch {
	case service.IsBadRequest(err):
		writeError(c, http.StatusBadRequest, err)
	case service.IsNotFound(err):
		writeError(c, http.StatusNotFound, err)
	default:
		global.AH_LOG.Error("chip handler unexpected error",
			zap.Error(err),
		)
		writeError(c, http.StatusInternalServerError, err)
	}
}
