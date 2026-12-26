package vcs

import "testing"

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
