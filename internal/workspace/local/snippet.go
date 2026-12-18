package local

import "unicode"

// maxSnippet is the most characters (code points) of a matching line the
// window is sent.
const maxSnippet = 200

// utf16Len is how many UTF-16 code units r takes: what Monaco and JS strings
// index by.
func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// snippet cuts a matching line to what the window shows. text is at most
// maxSnippet characters around the first match; col is the 1-based column of
// the first match in the whole line; ranges are every match inside text as
// [start, end) offsets in text. col and ranges count UTF-16 code units. The
// query is literal; matchCase false compares rune by rune with unicode
// lowering, so ranges mark the line's own casing. A line with no match (a
// query git found but this comparison does not, e.g. a different case folding)
// comes back cut from its start with no ranges and col 1.
func snippet(line, q string, matchCase bool) (text string, col int, ranges [][2]int) {
	lr := []rune(line)
	qr := []rune(q)
	first := indexRunes(lr, qr, 0, matchCase)
	if first < 0 {
		return string(lr[:min(len(lr), maxSnippet)]), 1, [][2]int{}
	}
	for _, r := range lr[:first] {
		col += utf16Len(r)
	}
	col++

	start, end := 0, len(lr)
	if len(lr) > maxSnippet {
		// Centre the match; a query longer than the window shows its start.
		start = first - max(maxSnippet-len(qr), 0)/2
		start = max(start, 0)
		end = start + maxSnippet
		if end > len(lr) {
			end = len(lr)
			start = end - maxSnippet
		}
	}

	// offs[i] is the UTF-16 offset in text of lr[start+i].
	offs := make([]int, end-start+1)
	for i, r := range lr[start:end] {
		offs[i+1] = offs[i] + utf16Len(r)
	}
	ranges = [][2]int{}
	for at := first; at >= 0 && at < end; at = indexRunes(lr, qr, at+len(qr), matchCase) {
		s, e := max(at, start), min(at+len(qr), end)
		if s < e {
			ranges = append(ranges, [2]int{offs[s-start], offs[e-start]})
		}
	}
	return string(lr[start:end]), col, ranges
}

// indexRunes is the index of the first occurrence of q in s at or after from,
// or -1. Without matchCase runes are compared lowered.
func indexRunes(s, q []rune, from int, matchCase bool) int {
	if len(q) == 0 {
		return -1
	}
	for i := from; i+len(q) <= len(s); i++ {
		ok := true
		for j, c := range q {
			d := s[i+j]
			if c != d && (matchCase || unicode.ToLower(c) != unicode.ToLower(d)) {
				ok = false
				break
			}
		}
		if ok {
			return i
		}
	}
	return -1
}
