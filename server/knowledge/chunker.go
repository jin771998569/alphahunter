package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

type ChunkOptions struct {
	MaxRunes     int
	OverlapRunes int
}

type Chunk struct {
	Index       int
	Heading     string
	Content     string
	StartOffset int
	EndOffset   int
	ContentHash string
	Locator     string
	TokenCount  int
}

func NormalizeText(raw string) string {
	raw = strings.ReplaceAll(raw, "\r\n", "\n")
	raw = strings.ReplaceAll(raw, "\r", "\n")
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}

	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	blankLines := 0
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			blankLines++
			if blankLines > 2 {
				continue
			}
			out = append(out, "")
			continue
		}
		blankLines = 0
		out = append(out, strings.TrimSpace(line))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func ChunkText(title, raw string, opts ChunkOptions) ([]Chunk, error) {
	if !utf8.ValidString(raw) {
		return nil, errors.New("knowledge: content is not valid UTF-8")
	}
	if opts.MaxRunes <= 0 {
		return nil, errors.New("knowledge: max runes must be positive")
	}
	if opts.OverlapRunes < 0 || opts.OverlapRunes >= opts.MaxRunes {
		return nil, errors.New("knowledge: overlap must be within max runes")
	}

	normalized := NormalizeText(raw)
	if normalized == "" {
		return nil, nil
	}
	runes := []rune(normalized)
	chunks := make([]Chunk, 0, (len(runes)+opts.MaxRunes-1)/opts.MaxRunes)
	for start := 0; start < len(runes); {
		end := start + opts.MaxRunes
		if end > len(runes) {
			end = len(runes)
		}
		if end < len(runes) {
			if boundary := lastLineBoundary(runes, start+1, end); boundary > start {
				end = boundary
			}
		}
		content := string(runes[start:end])
		if strings.TrimSpace(content) == "" {
			start = end
			continue
		}
		heading := headingAt(runes, start)
		if heading == "" {
			heading = strings.TrimSpace(title)
		}
		chunk := Chunk{
			Index:       len(chunks),
			Heading:     heading,
			Content:     content,
			StartOffset: start,
			EndOffset:   end,
			ContentHash: SHA256Hex(content),
			Locator:     fmt.Sprintf("chunk:%d", len(chunks)),
			TokenCount:  len(strings.Fields(content)),
		}
		if chunk.TokenCount == 0 {
			chunk.TokenCount = 1
		}
		chunks = append(chunks, chunk)
		if end >= len(runes) {
			break
		}

		next := end - opts.OverlapRunes
		if next <= start {
			next = end
		}
		start = next
	}
	return chunks, nil
}

func SHA256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func lastLineBoundary(runes []rune, start, end int) int {
	for i := end - 1; i >= start; i-- {
		if runes[i] == '\n' {
			return i + 1
		}
	}
	return 0
}

func headingAt(runes []rune, offset int) string {
	if offset < 0 {
		return ""
	}
	end := offset
	if end == 0 {
		end = len(runes)
		for i, r := range runes {
			if r == '\n' {
				end = i
				break
			}
		}
	}
	lines := strings.Split(string(runes[:end]), "\n")
	heading := ""
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "#") && len(strings.TrimLeft(trimmed, "#")) < len(trimmed) {
			heading = trimmed
		}
	}
	return heading
}
