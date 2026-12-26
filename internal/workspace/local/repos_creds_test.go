package local

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// A token may be the URL's whole userinfo: no error of a clone shows it, in
// its message or in the url the desktop fills its own message with.
func TestCloneErrorsHideATokenUsername(t *testing.T) {
	const token = "invented-token-123"
	raw := "https://" + token + "@github.com/owner/private.git"
	for name, stderr := range map[string]string{
		"git.clone_auth":   "fatal: could not read Password for '" + raw + "': terminal prompts disabled\n",
		"git.clone_failed": "fatal: something else about " + raw + "\n",
	} {
		r := NewRepos()
		r.run = func(context.Context, gitCall) (gitOut, error) {
			return gitOut{Code: 128, Stderr: []byte(stderr)}, nil
		}
		_, err := r.Clone(context.Background(), realParent(t), "", raw)
		code, params := workspace.CodeOf(err)
		if code != name {
			t.Fatalf("Clone = %v, want %s", err, name)
		}
		all := err.Error() + " " + params["url"] + " " + params["detail"]
		if strings.Contains(all, token) {
			t.Errorf("%s shows the token: %s", name, all)
		}
		if want := "https://xxxxx@github.com/owner/private.git"; params["url"] != want {
			t.Errorf("url = %q, want %q", params["url"], want)
		}
	}
}

func TestShownURL(t *testing.T) {
	for raw, want := range map[string]string{
		"https://me:s3cret@host/r.git": "https://xxxxx@host/r.git",
		"https://to ken@host/r.git":    "https://xxxxx@host/r.git",
		"ssh://git@host/r.git":         "ssh://git@host/r.git",
		"ssh://git:s3cret@host/r.git":  "ssh://git:xxxxx@host/r.git",
		"git@host:o/r.git":             "git@host:o/r.git",
		"https://host/o/r.git":         "https://host/o/r.git",
	} {
		if got := shownURL(raw); got != want {
			t.Errorf("shownURL(%q) = %q, want %q", raw, got, want)
		}
	}
}
