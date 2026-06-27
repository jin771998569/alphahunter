package akshare

import (
	"encoding/json"
	"strconv"

	"github.com/shopspring/decimal"
)

// marshalExtra is a tiny helper to turn a map into JSON bytes for
// model.Stock.Extra. Returns nil on failure (we'd rather store nothing
// than corrupt the row).
func marshalExtra(m map[string]any) []byte {
	b, err := json.Marshal(m)
	if err != nil {
		return nil
	}
	return b
}

// decimalFromString converts a string like "12.34" / "1.23e3" / "" to
// a decimal.NullDecimal. An empty / unparseable string returns the
// zero-value NullDecimal (Valid=false) so callers can store SQL NULL.
//
// We accept both raw numbers and scientific notation because eastmoney
// sometimes flips between them across endpoints (and the column type
// is decimal(20,4) which is more than enough for either).
func decimalFromString(s string) decimal.NullDecimal {
	if s == "" || s == "-" || s == "null" {
		return decimal.NullDecimal{}
	}
	// Fast path: try as a plain float first (handles "12.34" etc.).
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return decimal.NewNullDecimal(decimal.NewFromFloat(f))
	}
	// Slow path: let shopspring/decimal try the harder forms
	// ("1.23e3", "Infinity", etc.).
	if d, err := decimal.NewFromString(s); err == nil {
		return decimal.NewNullDecimal(d)
	}
	return decimal.NullDecimal{}
}
