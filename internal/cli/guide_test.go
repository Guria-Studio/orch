package cli

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/findings"
	"github.com/Guria-Studio/orch/internal/recipe"
)

var guideLanguages = []string{"en", "es", "pt"}

// The open models guide (F31.5) is followed by a person who has never used
// orch, so what it tells them to type has to exist.
func TestOpenModelsGuide(t *testing.T) {
	for _, lang := range guideLanguages {
		name := "OPEN-MODELS." + lang + ".md"
		guide := readDoc(t, name)

		root, _ := newRootCmd("test")
		checked, inFence := 0, false
		for _, line := range strings.Split(guide, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "```") {
				inFence = !inFence
				continue
			}
			if !inFence || !strings.HasPrefix(line, "orch ") {
				continue
			}
			checked++
			if problem := resolveInvocation(root, line); problem != "" {
				t.Errorf("%s: `%s`: %s", name, line, problem)
			}
		}
		if checked < 8 {
			t.Errorf("%s: found only %d orch lines in code blocks", name, checked)
		}

		if findings.Redact(guide, "") != guide {
			for i, line := range strings.Split(guide, "\n") {
				if got := findings.Redact(line, ""); got != line {
					t.Errorf("%s:%d: redaction changes the line to %q", name, i+1, got)
				}
			}
			t.Errorf("%s: redaction changes the file", name)
		}

		for _, want := range []string{"orch approve ocr",
			string(recipe.Simple), string(recipe.Economic), string(recipe.Own)} {
			if !strings.Contains(strings.ToLower(guide), want) {
				t.Errorf("%s: does not say %q", name, want)
			}
		}
	}
}

func readDoc(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// guideShape is what a translation may not change: the code blocks, byte for
// byte, and the level of each heading.
func guideShape(guide string) (blocks, headings []string) {
	var block strings.Builder
	inFence := false
	for _, line := range strings.SplitAfter(guide, "\n") {
		fence := strings.HasPrefix(strings.TrimSpace(line), "```")
		switch {
		case fence || inFence:
			block.WriteString(line)
			if fence {
				if inFence {
					blocks = append(blocks, block.String())
					block.Reset()
				}
				inFence = !inFence
			}
		case strings.HasPrefix(line, "#"):
			level, _, _ := strings.Cut(line, " ")
			headings = append(headings, level)
		}
	}
	return blocks, headings
}

func TestOpenModelsGuidesMatch(t *testing.T) {
	blocks, headings := guideShape(readDoc(t, "OPEN-MODELS.en.md"))
	if len(blocks) == 0 || len(headings) == 0 {
		t.Fatal("the English guide has no code block or no heading")
	}
	for _, lang := range guideLanguages[1:] {
		name := "OPEN-MODELS." + lang + ".md"
		gotBlocks, gotHeadings := guideShape(readDoc(t, name))
		if len(gotBlocks) != len(blocks) {
			t.Errorf("%s: %d code blocks, the English guide has %d", name, len(gotBlocks), len(blocks))
		}
		for i := range min(len(blocks), len(gotBlocks)) {
			if gotBlocks[i] != blocks[i] {
				t.Errorf("%s: code block %d differs from the English one:\n%s", name, i+1, gotBlocks[i])
			}
		}
		if !slices.Equal(gotHeadings, headings) {
			t.Errorf("%s: heading levels %v, want %v", name, gotHeadings, headings)
		}
	}
}

func TestOpenModelsGuidesAreLinked(t *testing.T) {
	for _, doc := range []string{"README.md", "MANUAL.en.md", "MANUAL.es.md", "MANUAL.pt.md"} {
		text := readDoc(t, doc)
		for _, lang := range guideLanguages {
			if link := "](OPEN-MODELS." + lang + ".md)"; !strings.Contains(text, link) {
				t.Errorf("%s: does not link OPEN-MODELS.%s.md", doc, lang)
			}
		}
	}
}
