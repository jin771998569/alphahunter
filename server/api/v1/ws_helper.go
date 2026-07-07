package v1

import (
	"strings"

	"alphahunter/service"
)

// filterCodes runs ValidateTsCode on each entry, returning the valid
// subset and the bad ones (so the handler can report them back to
// the client via {"type":"error","message":"invalid codes: ..."}).
//
// Empty / whitespace entries are silently dropped — they're not
// "invalid", just no-ops.
func filterCodes(in []string) (good []string, bad []string) {
	for _, c := range in {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if err := service.ValidateTsCode(c); err != nil {
			bad = append(bad, c)
			continue
		}
		good = append(good, c)
	}
	return
}

// joinCodes is a tiny helper for the error path; avoids pulling in
// fmt for one call site.
func joinCodes(cs []string) string {
	return strings.Join(cs, ",")
}
