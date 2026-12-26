package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/findings"
	"github.com/Guria-Studio/orch/internal/recipe"
)

// The open models guide (F31.5) is followed by a person who has never used
// orch, so what it tells them to type has to exist.
func TestOpenModelsGuide(t *testing.T) {
	for _, lang := range []string{"en"} {
		name := "OPEN-MODELS." + lang + ".md"
		raw, err := os.ReadFile(filepath.Join("..", "..", "docs", name))
		if err != nil {
			t.Fatal(err)
		}
		guide := string(raw)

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
