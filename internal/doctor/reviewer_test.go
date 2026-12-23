package doctor

import (
	"strings"
	"testing"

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
			fix:    "Set verify.reviewer to another provider",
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
