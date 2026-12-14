package local

import (
	"strings"
	"unicode/utf16"
	"testing"
)

// u16 is s as UTF-16 code units, the unit Monaco and JS strings index by.
func u16(s string) []uint16 { return utf16.Encode([]rune(s)) }

func sliceU16(s string, a, b int) string { return string(utf16.Decode(u16(s)[a:b])) }

func TestSnippetLongLineIsCutWithTheMatchInside(t *testing.T) {
	line := strings.Repeat("a", 500) + "NEEDLE" + strings.Repeat("b", 500)
	text, col, ranges := snippet(line, "NEEDLE", true)
	if n := len([]rune(text)); n > maxSnippet {
		t.Fatalf("snippet is %d characters; want at most %d", n, maxSnippet)
	}
	if col != 501 {
		t.Errorf("col = %d; want 501 (the column in the whole line)", col)
	}
	if len(ranges) != 1 {
		t.Fatalf("ranges = %v; want one", ranges)
	}
	if got := sliceU16(text, ranges[0][0], ranges[0][1]); got != "NEEDLE" {
		t.Errorf("range marks %q; want NEEDLE", got)
	}
}

func TestSnippetShortLineIsKept(t *testing.T) {
	text, col, ranges := snippet("let fuzzyScore = 1", "fuzzy", true)
	if text != "let fuzzyScore = 1" || col != 5 || len(ranges) != 1 || ranges[0] != [2]int{4, 9} {
		t.Errorf("got %q %d %v", text, col, ranges)
	}
}

func TestSnippetCountsUTF16UnitsAfterAnEmoji(t *testing.T) {
	// The emoji is two UTF-16 units but one rune and four bytes.
	text, col, ranges := snippet("😀 abc", "abc", true)
	if col != 4 {
		t.Errorf("col = %d; want 4", col)
	}
	if len(ranges) != 1 || ranges[0] != [2]int{3, 6} {
		t.Errorf("ranges = %v; want [[3 6]]", ranges)
	}
	if got := sliceU16(text, ranges[0][0], ranges[0][1]); got != "abc" {
		t.Errorf("range marks %q", got)
	}
}

func TestSnippetCutLineStillCountsUTF16(t *testing.T) {
	line := strings.Repeat("😀", 300) + "needle" + strings.Repeat("😀", 300)
	text, col, ranges := snippet(line, "needle", true)
	if col != 601 {
		t.Errorf("col = %d; want 601", col)
	}
	if len(ranges) != 1 {
		t.Fatalf("ranges = %v", ranges)
	}
	if got := sliceU16(text, ranges[0][0], ranges[0][1]); got != "needle" {
		t.Errorf("range marks %q", got)
	}
	if n := len([]rune(text)); n > maxSnippet {
		t.Errorf("snippet is %d characters", n)
	}
}

func TestSnippetMarksEveryOccurrenceInside(t *testing.T) {
	text, _, ranges := snippet("ab ab ab", "ab", true)
	if len(ranges) != 3 {
		t.Fatalf("ranges = %v; want 3", ranges)
	}
	for _, r := range ranges {
		if got := sliceU16(text, r[0], r[1]); got != "ab" {
			t.Errorf("range %v marks %q", r, got)
		}
	}
}

func TestSnippetOccurrencesOutsideTheWindowAreNotMarked(t *testing.T) {
	line := "x" + strings.Repeat("-", 600) + "x"
	text, _, ranges := snippet(line, "x", true)
	for _, r := range ranges {
		if r[0] < 0 || r[1] > len(u16(text)) || r[0] >= r[1] {
			t.Errorf("range %v outside a text of %d units", r, len(u16(text)))
		}
	}
	if len(ranges) != 1 {
		t.Errorf("ranges = %v; want only the first x", ranges)
	}
}

func TestSnippetQueryLongerThanTheWindowStaysInside(t *testing.T) {
	q := strings.Repeat("q", 400)
	text, _, ranges := snippet("z"+q+"z", q, true)
	if len(ranges) != 1 || ranges[0][0] < 0 || ranges[0][1] > len(u16(text)) {
		t.Errorf("ranges = %v for a text of %d units", ranges, len(u16(text)))
	}
}

func TestSnippetIgnoreCaseMarksTheOriginalCasing(t *testing.T) {
	text, col, ranges := snippet("call FuzzyScore() and FUZZYSCORE", "fuzzyscore", false)
	if col != 6 {
		t.Errorf("col = %d; want 6", col)
	}
	if len(ranges) != 2 {
		t.Fatalf("ranges = %v; want 2", ranges)
	}
	if a, b := sliceU16(text, ranges[0][0], ranges[0][1]), sliceU16(text, ranges[1][0], ranges[1][1]); a != "FuzzyScore" || b != "FUZZYSCORE" {
		t.Errorf("marked %q and %q", a, b)
	}
}

func TestSnippetMatchCaseDoesNotMatchOtherCasing(t *testing.T) {
	if _, _, ranges := snippet("FuzzyScore", "fuzzyscore", true); len(ranges) != 0 {
		t.Errorf("ranges = %v; want none", ranges)
	}
}
