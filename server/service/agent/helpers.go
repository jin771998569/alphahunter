package agent

import (
	"encoding/json"
	"time"

	"github.com/shopspring/decimal"
)

// jsonMarshal / jsonUnmarshal are thin wrappers so the agent package
// doesn't pull encoding/json everywhere it would otherwise shadow
// service's helpers. Same JSON semantics; just a local name.
func jsonMarshal(v any) ([]byte, error)   { return json.Marshal(v) }
func jsonUnmarshal(data []byte, v any) error { return json.Unmarshal(data, v) }

// nullDecimalToFloatShim converts decimal.NullDecimal to float64
// (0 when invalid). Mirrors service.nullDecimalToFloat without an
// import cycle.
func nullDecimalToFloatShim(d decimal.NullDecimal) float64 {
	if !d.Valid {
		return 0
	}
	return d.Decimal.InexactFloat64()
}

func timeAddDays(n int) time.Time { return time.Now().AddDate(0, 0, n) }
func timeNow() time.Time          { return time.Now() }