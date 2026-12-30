package engine

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
)

type unreadableDiff struct{ WorktreeManager }

func (unreadableDiff) Diff(context.Context, string) (string, error) {
	return "", errors.New("the diff cannot be read")
}

// Without the net diff the commits are still what a push would publish.
func TestAnUnreadableDiffDoesNotSkipTheCommits(t *testing.T) {
	secret := "echo 'const t = \"" + guardFakeToken + "\"' > secret.ts; git add -A; " + historyCommit + " one"
	for script, blocked := range map[string]bool{secret: true, "echo ok > done.txt": false} {
		f, remote := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
		f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
		f.s.Worktree = unreadableDiff{f.s.Worktree}
		write(t, filepath.Join(f.fakeDir, "C-1.sh"), script)

		f.runOnce(t)

		got, _ := f.s.Queue.Status("C-1")
		if (got == model.StatusBlocked) != blocked {
			t.Errorf("secret %v: status = %q, notes %q", blocked, got, f.backend.notes)
		}
		sent := published(t, remote)
		if strings.Contains(sent, guardFakeToken) || strings.Contains(sent, "done.txt") == blocked {
			t.Errorf("secret %v: wrong thing published", blocked)
		}
	}
}

// Changes the guard cannot read neither land nor are pushed past a rule set to
// block that nothing else checks. The commits a push publishes are read for
// secrets only, and a local merge has none to read.
func TestAnUnreadableDiffStopsWhatNothingElseChecks(t *testing.T) {
	agent := "echo 'const t = \"" + guardFakeToken + "\"' > secret.ts; git add -A; " + historyCommit + " one"
	for _, tc := range []struct {
		name    string
		local   bool
		guard   config.Guard
		blocked bool
	}{
		{"local merge, secrets", true, config.Guard{Secrets: "block"}, true},
		{"local merge, secrets warned of", true, config.Guard{Secrets: "warn", Debug: "warn", Protected: "block"}, false},
		{"push, debug", false, config.Guard{Debug: "block"}, true},
		{"push, a protected path", false, config.Guard{Protected: "block", ProtectedPaths: []string{"x"}}, true},
		{"push, no protected path", false, config.Guard{Secrets: "off", Debug: "warn", Protected: "block"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var f *reapFixture
			var reached func() bool // the work is on the base, or on the remote
			if tc.local {
				var root string
				f, root, _ = landFixture(t, &scriptedVerifier{answers: []string{""}}, false)
				reached = func() bool { return onMain(t, root, "secret.ts") }
			} else {
				var remote string
				f, remote = verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
				reached = func() bool { return strings.Contains(published(t, remote), "secret.ts") }
			}
			f.s.Opts.Cfg.Guard = tc.guard
			f.s.Worktree = unreadableDiff{f.s.Worktree}
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), agent)

			f.runOnce(t)

			got, _ := f.s.Queue.Status("C-1")
			notes := strings.Join(f.backend.notes, "\n")
			if (got == model.StatusBlocked) != tc.blocked || reached() == tc.blocked {
				t.Errorf("status %q, published %v, notes %q", got, reached(), notes)
			}
			if tc.blocked && !strings.Contains(notes, "could not read the task's changes") {
				t.Errorf("reason = %q", notes)
			}
		})
	}
}
