package tencent

import (
	"strings"

	"alphahunter/source"
)

func toTencentSymbol(tsCode string) (string, error) {
	parts := strings.Split(strings.TrimSpace(tsCode), ".")
	if len(parts) != 2 || len(parts[0]) != 6 {
		return "", source.Wrap("tencent:bad-ts-code", source.ErrBadRequest)
	}

	var prefix string
	switch strings.ToUpper(parts[1]) {
	case "SH":
		prefix = "sh"
	case "SZ":
		prefix = "sz"
	case "BJ":
		prefix = "bj"
	default:
		return "", source.Wrap("tencent:bad-market", source.ErrBadRequest)
	}
	for _, r := range parts[0] {
		if r < '0' || r > '9' {
			return "", source.Wrap("tencent:bad-symbol", source.ErrBadRequest)
		}
	}
	return prefix + parts[0], nil
}
