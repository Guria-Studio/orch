package report

import (
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// docSection is what docs/TELEMETRY.md says under one heading.
func docSection(t *testing.T, heading string) string {
	t.Helper()
	doc, err := os.ReadFile("../../../docs/TELEMETRY.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(doc), "\n"+heading+"\n")
	if !found {
		t.Fatalf("docs/TELEMETRY.md has no %q", heading)
	}
	if next := regexp.MustCompile(`(?m)^#{1,3} `).FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	return rest
}

// The documented fields are those of the envelope, no more and no fewer.
func TestDocumentedFields(t *testing.T) {
	var documented []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_.]+)` \\|").FindAllStringSubmatch(docSection(t, "## What a report carries, field by field"), -1) {
		documented = append(documented, m[1])
	}
	slices.Sort(documented)
	if got := envelopeKeys(t); !slices.Equal(documented, got) {
		t.Errorf("fields:\ndocumented %q\n      sent %q", documented, got)
	}
}

// The documented words of the closed lists are the code's.
func TestDocumentedWords(t *testing.T) {
	words := docSection(t, "### The words a report can hold")
	for label, names := range map[string][]string{
		"`tags.component`":        componentNames,
		"`exception.values.type`": kindNames,
		"`tags.code`":             codeNames,
		"`tags.os`":               osNames,
		"`tags.arch`":             archNames,
	} {
		var row string
		for line := range strings.Lines(words) {
			if strings.HasPrefix(line, "| "+label+" |") {
				row = line
			}
		}
		var documented []string
		for _, m := range regexp.MustCompile("`([a-z0-9_]+)`").FindAllStringSubmatch(strings.TrimPrefix(row, "| "+label+" |"), -1) {
			documented = append(documented, m[1])
		}
		want := slices.Clone(names)
		slices.Sort(want)
		slices.Sort(documented)
		if !slices.Equal(documented, slices.Compact(want)) {
			t.Errorf("%s:\ndocumented %q\n      code %q", label, documented, want)
		}
	}
}

func TestDocumentedLimits(t *testing.T) {
	limits := docSection(t, "## Limits")
	for _, row := range []string{
		fmt.Sprintf("| Reports waiting to be sent | %d |", maxQueued),
		fmt.Sprintf("| New reports in a day | %d |", maxPerDay),
		fmt.Sprintf("| The same error | once every %d hours |", int(day/time.Hour)),
		fmt.Sprintf("| A report that could not be sent is dropped after | %d days |", int(maxAge/(24*time.Hour))),
		fmt.Sprintf("| ... or after this many failed answers (408, 429, 5xx) | %d |", maxAttempts),
		"| A report the collector refuses (any other 4xx) is deleted after | 1 answer |",
		fmt.Sprintf("| A send takes at most | %d s |", int(defaultTimeout/time.Second)),
		fmt.Sprintf("| Places in orch's code per report | %d |", maxFrames),
	} {
		if !strings.Contains(limits, "\n"+row+"\n") {
			t.Errorf("docs/TELEMETRY.md, Limits, lacks the row %q", row)
		}
	}
}
