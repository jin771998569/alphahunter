package knowledge

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeText_CRLFAndBlankLines(t *testing.T) {
	raw := "\r\n  第一行\r\n\r\n\r\n\r\n第二行  \r"
	got := NormalizeText(raw)
	want := "第一行\n\n\n第二行"
	if got != want {
		t.Fatalf("NormalizeText() = %q, want %q", got, want)
	}
}

func TestChunkText_RejectsInvalidUTF8(t *testing.T) {
	_, err := ChunkText("title", string([]byte{0xff, 0xfe}), ChunkOptions{MaxRunes: 10})
	if err == nil {
		t.Fatal("ChunkText() error = nil, want invalid UTF-8 error")
	}
}

func TestChunkText_RejectsInvalidOptions(t *testing.T) {
	tests := []struct {
		name string
		opts ChunkOptions
	}{
		{name: "zero max", opts: ChunkOptions{}},
		{name: "negative max", opts: ChunkOptions{MaxRunes: -1}},
		{name: "overlap equals max", opts: ChunkOptions{MaxRunes: 10, OverlapRunes: 10}},
		{name: "overlap greater max", opts: ChunkOptions{MaxRunes: 10, OverlapRunes: 11}},
		{name: "negative overlap", opts: ChunkOptions{MaxRunes: 10, OverlapRunes: -1}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ChunkText("title", "content", tc.opts)
			if err == nil {
				t.Fatal("ChunkText() error = nil, want validation error")
			}
		})
	}
}

func TestChunkText_PreservesHeadingAndRuneOffsets(t *testing.T) {
	raw := "# 研究结论\n\n市场偏强，关注新能源。\n\n风险来自海外波动。"
	chunks, err := ChunkText("个人笔记", raw, ChunkOptions{MaxRunes: 12, OverlapRunes: 2})
	if err != nil {
		t.Fatalf("ChunkText() error = %v", err)
	}
	if len(chunks) < 2 {
		t.Fatalf("len(chunks) = %d, want at least 2", len(chunks))
	}
	for i, chunk := range chunks {
		if chunk.Index != i {
			t.Errorf("chunk[%d].Index = %d, want %d", i, chunk.Index, i)
		}
		if chunk.Heading != "# 研究结论" {
			t.Errorf("chunk[%d].Heading = %q, want %q", i, chunk.Heading, "# 研究结论")
		}
		if chunk.Locator != "chunk:"+itoa(i) {
			t.Errorf("chunk[%d].Locator = %q", i, chunk.Locator)
		}
		if chunk.StartOffset < 0 || chunk.EndOffset <= chunk.StartOffset {
			t.Errorf("chunk[%d] offsets = %d..%d, want increasing rune offsets",
				i, chunk.StartOffset, chunk.EndOffset)
		}
		if !utf8.ValidString(chunk.Content) {
			t.Errorf("chunk[%d].Content is invalid UTF-8", i)
		}
	}
	if chunks[0].StartOffset != 0 {
		t.Errorf("first chunk start = %d, want 0", chunks[0].StartOffset)
	}
}

func TestChunkText_IsDeterministicAndHashesContent(t *testing.T) {
	raw := "# Title\n\nalpha beta gamma delta"
	opts := ChunkOptions{MaxRunes: 10, OverlapRunes: 2}
	first, err := ChunkText("doc", raw, opts)
	if err != nil {
		t.Fatalf("first ChunkText() error = %v", err)
	}
	second, err := ChunkText("doc", raw, opts)
	if err != nil {
		t.Fatalf("second ChunkText() error = %v", err)
	}
	if len(first) != len(second) {
		t.Fatalf("chunk counts differ: %d vs %d", len(first), len(second))
	}
	for i := range first {
		if first[i] != second[i] {
			t.Errorf("chunk[%d] differs between runs: %#v vs %#v", i, first[i], second[i])
		}
		if first[i].ContentHash != SHA256Hex(first[i].Content) {
			t.Errorf("chunk[%d] hash does not match content", i)
		}
		if first[i].TokenCount < 1 {
			t.Errorf("chunk[%d] token count = %d, want >= 1", i, first[i].TokenCount)
		}
	}
}

func TestChunkText_AppliesOverlapWithoutEmptyChunks(t *testing.T) {
	raw := strings.Repeat("x", 31)
	chunks, err := ChunkText("doc", raw, ChunkOptions{MaxRunes: 10, OverlapRunes: 3})
	if err != nil {
		t.Fatalf("ChunkText() error = %v", err)
	}
	if len(chunks) < 4 {
		t.Fatalf("len(chunks) = %d, want at least 4", len(chunks))
	}
	for i, chunk := range chunks {
		if strings.TrimSpace(chunk.Content) == "" {
			t.Errorf("chunk[%d] is empty", i)
		}
		if i > 0 && chunk.StartOffset >= chunks[i-1].EndOffset {
			t.Errorf("chunk[%d] start = %d, want overlap before previous end %d",
				i, chunk.StartOffset, chunks[i-1].EndOffset)
		}
	}
}

func itoa(n int) string {
	const digits = "0123456789"
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = digits[n%10]
		n /= 10
	}
	return string(buf[i:])
}
