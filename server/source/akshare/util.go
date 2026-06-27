package akshare

import "encoding/json"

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