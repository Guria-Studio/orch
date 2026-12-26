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
