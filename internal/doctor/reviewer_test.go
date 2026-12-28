package doctor

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
)

func installed(names ...string) func(string) bool {
	return func(b string) bool {
		for _, n := range names {
			if n == b {
				return true
			}
		}
		return false
	}
}

func reviewCfg(reviewer string) config.Config {
	return config.Config{Verify: config.Verify{Enabled: true, Review: true, Reviewer: reviewer}}
}

func TestCheckReviewer(t *testing.T) {
	tests := map[string]struct {
		cfg     config.Config
		writers []string
		onPath  func(string) bool
		status  Status
		detail  []string // each must be in Detail
		fix     string   // must be in Remediation
	}{
		"review off": {
			cfg: config.Config{Verify: config.Verify{Enabled: true}}, writers: []string{"claude"},
			onPath: installed("claude"), status: StatusSkip,
		},
		"verify off": {
			cfg: config.Config{Verify: config.Verify{Review: true}}, writers: []string{"claude"},
			onPath: installed("claude"), status: StatusSkip,
		},
		"another installed provider reviews": {
			cfg: reviewCfg(""), writers: []string{"claude", "codex"},
			onPath: installed("claude", "codex"), status: StatusOK,
			detail: []string{"claude's tasks by codex", "codex's tasks by claude"},
		},
		// The homelab case: verify.reviewer names a CLI that is not there,
		// and another installed one reviews in its place (#1002).
		"the configured reviewer is not installed": {
			cfg: reviewCfg("codex"), writers: []string{"claude"},
			onPath: installed("claude", "gemini"), status: StatusWarn,
			detail: []string{"verify.reviewer is codex", "not installed", "claude's tasks by gemini"},
			fix:    "gemini",
		},
		// #628 review: the configured reviewer's own tasks have another
		// installed provider, and the others' have nobody left.
		"the configured reviewer is not installed but also writes": {
			cfg: reviewCfg("codex"), writers: []string{"codex", "claude"},
			onPath: installed("claude"), status: StatusWarn,
			detail: []string{"can review claude's tasks", "merge unreviewed", "codex's tasks by claude"},
			fix:    "Install codex",
		},
		"the configured reviewer cannot run read-only": {
			cfg: reviewCfg("agy"), writers: []string{"claude"},
			onPath: installed("claude", "gemini", "agy"), status: StatusWarn,
			detail: []string{"verify.reviewer is agy", "read-only", "claude's tasks by gemini"},
			fix:    "Set verify.reviewer to claude, gemini, codex or opencode",
		},
		// It says what it knows and no more: all of #1002's reviewers were
		// installed, and none reviewed.
		"installed is not the same as able to review": {
			cfg: reviewCfg(""), writers: []string{"claude"},
			onPath: installed("claude", "codex"), status: StatusOK,
			detail: []string{"installed reviewer", "turned on shows when it is asked"},
		},
		"nobody but the writer is installed": {
			cfg: reviewCfg(""), writers: []string{"claude"},
			onPath: installed("claude"), status: StatusWarn,
			detail: []string{"claude's tasks", "merge unreviewed"},
			fix:    "Install one of gemini, codex, opencode",
		},
		// #1069: a reviewer orch cannot use is said also when it wrote every
		// task, so that nobody is "replaced".
		"a reviewer orch cannot use, which wrote every task": {
			cfg: reviewCfg("muse"), writers: []string{"muse"},
			onPath: installed("claude", "muse"), status: StatusWarn,
			detail: []string{"verify.reviewer is muse", "cannot review with", "claude, gemini, codex or opencode", "muse's tasks by claude"},
			fix:    "Set verify.reviewer to claude, gemini, codex or opencode",
		},
		"a reviewer orch cannot use, not installed either": {
			cfg: reviewCfg("muse"), writers: []string{"muse"},
			onPath: installed("claude"), status: StatusWarn,
			detail: []string{"cannot review with", "muse's tasks by claude"},
			fix:    "Set verify.reviewer to claude",
		},
		"a reviewer orch cannot use, and nobody to review": {
			cfg: reviewCfg("muse"), writers: []string{"muse"},
			onPath: installed("muse"), status: StatusWarn,
			detail: []string{"cannot review with", "can review muse's tasks", "merge unreviewed"},
			fix:    "Install one of claude",
		},
		"a reviewer orch cannot use, with no task yet": {
			cfg: reviewCfg("muse"), writers: nil,
			onPath: installed("codex", "muse"), status: StatusWarn,
			detail: []string{"cannot review with", "codex reviews in its place"},
		},
		"a reviewer orch cannot use, with no task and nobody": {
			cfg: reviewCfg("muse"), writers: nil,
			onPath: installed("muse"), status: StatusWarn,
			detail: []string{"cannot review with", "no installed provider can review in its place"},
		},
		// A configured reviewer that wrote the task gives way to another
		// installed one, as verify does (#539).
		"the configured reviewer wrote the task, another reviews it": {
			cfg: reviewCfg("claude"), writers: []string{"claude"},
			onPath: installed("claude", "opencode"), status: StatusOK,
			detail: []string{"claude's tasks by opencode"},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			c := CheckReviewer(tc.cfg, tc.writers, tc.onPath)
			if c.Name != "verify.reviewer" || c.Status != tc.status {
				t.Fatalf("check = %+v, want %s", c, tc.status)
			}
			for _, d := range tc.detail {
				if !strings.Contains(c.Detail, d) {
					t.Errorf("detail %q lacks %q", c.Detail, d)
				}
			}
			if !strings.Contains(c.Remediation, tc.fix) {
				t.Errorf("remediation %q lacks %q", c.Remediation, tc.fix)
			}
		})
	}
}

func TestReviewerIsABackendsCheck(t *testing.T) {
	checks := []Check{{Name: "verify.reviewer"}}
	SetSections(checks)
	if checks[0].Section != "backends" {
		t.Errorf("section = %q, want backends", checks[0].Section)
	}
}

// ocrMachine is a project, a HOME with orch's OCR folder, and a fake `ocr` of
// this version alone on PATH (none for ""). The fake answers the key probe
// with probeExit, leaves a session as OCR does, and logs each call.
func ocrMachine(t *testing.T, version string, probeExit int) (root, home, log string) {
	t.Helper()
	home, root = t.TempDir(), t.TempDir()
	bin := t.TempDir()
	log = filepath.Join(t.TempDir(), "calls")
	t.Setenv("HOME", home)
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if err := os.MkdirAll(filepath.Join(home, ".orch", "ocr"), 0o700); err != nil {
		t.Fatal(err)
	}
	if version == "" {
		return root, home, log
	}
	script := `#!/bin/sh
if [ "$1" = version ]; then echo "open-code-review v` + version + ` (x)"; exit 0; fi
echo "$OCR_HOME|$*" >> '` + log + `'
s="$OCR_HOME/sessions/$(pwd | tr / -)"
mkdir -p "$s" && echo x > "$s/id.jsonl"
exit ` + strconv.Itoa(probeExit) + `
`
	if err := os.WriteFile(filepath.Join(bin, "ocr"), []byte(script), 0o700); err != nil { // #nosec G306 -- a fake executable
		t.Fatal(err)
	}
	return root, home, log
}

func approveOCRFor(t *testing.T, root, home string) {
	t.Helper()
	key, err := approvals.ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	entry := approvals.OCR{Provider: "openrouter", Model: "vendor/model-1"}
	if err := approvals.ApproveOCR(filepath.Join(home, ".orch", "approvals.json"), key, entry, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func ocrCfg() config.Config {
	cfg := reviewCfg("ocr")
	cfg.Verify.ReviewModel, cfg.Verify.OCRProvider = "vendor/model-1", "openrouter"
	return cfg
}

func TestCheckRunReviewerOCR(t *testing.T) {
	const sentence = "Open Code Review will send this project's code to OpenRouter (model vendor/model-1)."
	const setKey = `OCR_HOME="$HOME/.orch/ocr" ocr config provider`
	for _, tc := range []struct {
		name      string
		version   string
		probeExit int
		approved  bool
		status    Status
		detail    []string
		fix       []string
	}{
		{"missing", "", 0, true, StatusWarn,
			[]string{sentence, "ocr is not installed"}, []string{"brew install open-code-review"}},
		{"old", "1.14.0", 0, true, StatusWarn,
			[]string{"ocr 1.14.0 is too old", "1.15.1"}, []string{"brew upgrade open-code-review"}},
		{"not approved", "1.15.1", 0, false, StatusWarn,
			[]string{"not approved", "a key is set"}, []string{"orch approve ocr"}},
		{"no key", "1.15.1", 1, true, StatusWarn,
			[]string{sentence, "no key is set"}, []string{setKey}},
		{"the probe says neither", "1.15.1", 3, true, StatusWarn,
			[]string{"could not tell whether a key is set"}, nil},
		{"ready", "1.15.1", 0, true, StatusOK,
			[]string{sentence, "a key is set"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root, home, log := ocrMachine(t, tc.version, tc.probeExit)
			if tc.approved {
				approveOCRFor(t, root, home)
			}
			c := CheckRunReviewer(context.Background(), root, ocrCfg(), []string{"claude"}, installed("claude", "codex", "ocr"))
			if c.Name != "verify.reviewer" || c.Status != tc.status {
				t.Fatalf("check = %+v, want %s", c, tc.status)
			}
			for _, d := range tc.detail {
				if !strings.Contains(c.Detail, d) {
					t.Errorf("detail %q lacks %q", c.Detail, d)
				}
			}
			for _, f := range tc.fix {
				if !strings.Contains(c.Remediation, f) {
					t.Errorf("remediation %q lacks %q", c.Remediation, f)
				}
			}
			if !tc.approved && strings.Contains(c.Detail, "will send") {
				t.Errorf("detail says code is sent when nothing is approved: %q", c.Detail)
			}
			calls, _ := os.ReadFile(log)
			if tc.version != "1.15.1" {
				if len(calls) != 0 {
					t.Errorf("an ocr that is not usable was run: %q", calls)
				}
				return
			}
			want := filepath.Join(home, ".orch", "ocr") + "|review --from HEAD --to HEAD --format json --audience agent --provider openrouter --model vendor/model-1\n"
			if string(calls) != want {
				t.Errorf("calls = %q, want %q", calls, want)
			}
			if left, _ := os.ReadDir(filepath.Join(home, ".orch", "ocr", "sessions")); len(left) != 0 {
				t.Errorf("the probe's session is left: %v", left)
			}
		})
	}
}

// With no settings folder of orch's own there is no key, and doctor makes none.
func TestCheckRunReviewerOCRWithoutItsFolder(t *testing.T) {
	root, home, log := ocrMachine(t, "1.15.1", 0)
	if err := os.RemoveAll(filepath.Join(home, ".orch", "ocr")); err != nil {
		t.Fatal(err)
	}
	c := CheckRunReviewer(context.Background(), root, ocrCfg(), []string{"claude"}, installed("claude", "codex"))
	if !strings.Contains(c.Detail, "no key is set") {
		t.Errorf("check = %+v", c)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Errorf("ocr review ran (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".orch", "ocr")); !os.IsNotExist(err) {
		t.Errorf("the folder was made (%v)", err)
	}
}

// An OCR that reviews nothing leaves the work to another provider; with none,
// it merges unreviewed.
func TestCheckRunReviewerOCRWithNobodyElse(t *testing.T) {
	root, _, _ := ocrMachine(t, "", 0)
	c := CheckRunReviewer(context.Background(), root, ocrCfg(), []string{"claude"}, installed("claude"))
	if !strings.Contains(c.Detail, "merge unreviewed") {
		t.Errorf("check = %+v", c)
	}
}

func TestCheckRunReviewerAnotherReviewerUnchanged(t *testing.T) {
	root, _, log := ocrMachine(t, "1.15.1", 0)
	for _, cfg := range []config.Config{reviewCfg("codex"), reviewCfg("")} {
		onPath := installed("claude", "codex")
		got := CheckRunReviewer(context.Background(), root, cfg, []string{"claude"}, onPath)
		if want := CheckReviewer(cfg, []string{"claude"}, onPath); !reflect.DeepEqual(got, want) {
			t.Errorf("check = %+v, want %+v", got, want)
		}
	}
	off := ocrCfg()
	off.Verify.Review = false
	if c := CheckRunReviewer(context.Background(), root, off, nil, installed()); c.Status != StatusSkip {
		t.Errorf("check = %+v, want skip", c)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Errorf("ocr ran (%v)", err)
	}
}
