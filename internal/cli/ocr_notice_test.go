package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Each line `orch run` says about Open Code Review (F30.1.T4): where the code
// goes once approved, how to approve until then, nothing for another reviewer.
func TestRunSaysWhereTheCodeGoes(t *testing.T) {
	const sentence = "Open Code Review will send this project's code to OpenRouter (model vendor/model-1)."
	const howTo = "run `orch approve ocr`"
	for _, tc := range []struct {
		name, reviewer, review string
		approved               bool
		want, not              []string
	}{
		{"approved", "ocr", "true", true, []string{"note: " + sentence}, []string{howTo}},
		{"not approved", "ocr", "true", false, []string{howTo, "merge unreviewed"}, []string{"will send"}},
		{"another reviewer", "codex", "true", true, nil, []string{"Open Code Review", "approve ocr"}},
		{"review off", "ocr", "false", true, nil, []string{"Open Code Review", "approve ocr"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home, _, _ := hookedProject(t, "claude/haiku", "verify:\n  enabled: true\n  review: "+tc.review+
				"\n  reviewer: "+tc.reviewer+"\n  review_model: vendor/model-1\n")
			bin := t.TempDir()
			if err := os.WriteFile(filepath.Join(bin, "ocr"), []byte("#!/bin/sh\necho 'open-code-review v1.15.1'\n"), 0o700); err != nil { // #nosec G306 -- a fake executable
				t.Fatal(err)
			}
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			if tc.approved {
				key, err := approvals.ProjectKey(root)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
					t.Fatal(err)
				}
				entry := approvals.OCR{Provider: "openrouter", Model: "vendor/model-1"}
				if err := approvals.ApproveOCR(filepath.Join(home, ".orch", "approvals.json"), key, entry, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			// The notice comes before the first dispatch; how the run ends is
			// not this test's.
			out, _ := runHooked(t, root)
			for _, w := range tc.want {
				if !strings.Contains(out, w) {
					t.Errorf("stderr lacks %q:\n%s", w, out)
				}
			}
			// The note says it; preflight's line would say it twice.
			if n := strings.Count(out, "approve ocr"); n > 1 {
				t.Errorf("stderr says how to approve %d times:\n%s", n, out)
			}
			for _, n := range tc.not {
				if strings.Contains(out, n) {
					t.Errorf("stderr has %q:\n%s", n, out)
				}
			}
		})
	}
}
