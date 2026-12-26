package vcs

import (
	"strings"
	"testing"
)

// TestPRHead reads state and head from both forges; an unknown GitLab state
// is open, never merged.
func TestPRHead(t *testing.T) {
	const gh, gl = "https://github.com/o/r/pull/7", "https://gitlab.com/o/r/-/merge_requests/7"
	for _, c := range []struct {
		name, env, out, url string
		p                   HeadReader
		want                PRHead
	}{
		{"github open", "FAKE_GH_VIEW_STDOUT", `{"state":"OPEN","headRefOid":"abc"}`, gh, NewGitHubProvider(), PRHead{PROpen, "abc"}},
		{"github merged", "FAKE_GH_VIEW_STDOUT", `{"state":"MERGED","headRefOid":"abc"}`, gh, NewGitHubProvider(), PRHead{PRMerged, "abc"}},
		{"gitlab opened", "FAKE_GLAB_VIEW_STDOUT", `{"state":"opened","sha":"def"}`, gl, NewGitLabProvider("gitlab.com"), PRHead{PROpen, "def"}},
		{"gitlab merged", "FAKE_GLAB_VIEW_STDOUT", `{"state":"merged","sha":"def"}`, gl, NewGitLabProvider("gitlab.com"), PRHead{PRMerged, "def"}},
		{"gitlab locked", "FAKE_GLAB_VIEW_STDOUT", `{"state":"locked","sha":"def"}`, gl, NewGitLabProvider("gitlab.com"), PRHead{PROpen, "def"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			withFakeBin(t)
			t.Setenv(c.env, c.out)
			got, err := c.p.PRHead(c.url)
			if err != nil || got != c.want {
				t.Errorf("PRHead = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}

// TestMergeHead names the checked head to the forge's CLI, and merges nothing
// without one.
func TestMergeHead(t *testing.T) {
	for _, c := range []struct {
		name, url, want string
		p               HeadMerger
		log             func(*testing.T) string
	}{
		{"github", "https://github.com/o/r/pull/7", "--squash --match-head-commit abc", NewGitHubProvider(), ghLog},
		{"gitlab", "https://gitlab.com/o/r/-/merge_requests/7", "--squash --sha abc", NewGitLabProvider("gitlab.com"), glabLog},
	} {
		t.Run(c.name, func(t *testing.T) {
			withFakeBin(t)
			log := c.log(t)
			if err := c.p.MergeHead(c.url, ""); err == nil {
				t.Error("MergeHead with no head merged")
			}
			if err := c.p.MergeHead(c.url, "abc"); err != nil {
				t.Fatal(err)
			}
			if got := readLog(t, log); !strings.Contains(got, c.want) || strings.Count(got, " merge ") != 1 {
				t.Errorf("invocations %q, want one merge with %q", got, c.want)
			}
		})
	}
}
