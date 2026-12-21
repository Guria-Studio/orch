package main

import (
	"strings"
	"testing"
)

// A license file that is itself markdown (modernc.org/sqlite's
// LICENSE-3RD-PARTY.md) carries its own code fences; the fence around it must
// be longer than any backtick run inside, or the inner fence closes it early.
func TestFenceOutrunsInnerBackticks(t *testing.T) {
	cases := []struct {
		text, want string
	}{
		{"plain text", "```"},
		{"inline `code` and ``double``", "```"},
		{"a block:\n```text\nx\n```\n", "````"},
		{"```\nthen ````\nfour\n````\n", "`````"},
	}
	for _, c := range cases {
		if got := fence(c.text); got != c.want {
			t.Errorf("fence(%q) = %q, want %q", c.text, got, c.want)
		}
		// Whatever the length, no line of the text may close the block.
		f := fence(c.text)
		for _, line := range strings.Split(c.text, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), f) {
				t.Errorf("fence(%q) = %q: line %q would close it", c.text, f, line)
			}
		}
	}
}
