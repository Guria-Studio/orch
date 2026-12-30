package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/guard"
)

// guardGitTimeout bounds each git command GuardBranch runs.
const guardGitTimeout = time.Minute

// GuardBranch runs the pre-PR guard (#484) on branch, which no run did: work
// left uncommitted is salvaged whole, an .env nobody ignored included. Unlike
// a run's own check it reads each commit for secrets too, since a push
// publishes them all. `orch task salvage --accept` and Accept are its callers.
func GuardBranch(ctx context.Context, root, base, branch string, g config.Guard) (blocked, warned []string, err error) {
	diff, err := guardRead(ctx, root, branch, "diff", "--text", "--no-color", "--no-ext-diff", "--no-textconv", base+"..."+branch)
	if err != nil {
		return nil, nil, err
	}
	found, err := ScanWithHistory(ctx, root, diff, g, base+".."+branch)
	if err != nil {
		return nil, nil, err
	}
	blocked, warned = guard.Sort(found, g.Mode)
	return blocked, warned, nil
}

// ScanWithHistory scans diff, a net one, and each commit of revs for secrets:
// one a later commit deletes is out of the diff and still published by a push.
func ScanWithHistory(ctx context.Context, dir, diff string, g config.Guard, revs ...string) ([]guard.Finding, error) {
	found := guard.Scan(diff, g.ProtectedPaths...)
	if mode := g.Mode(guard.RuleSecrets); len(revs) == 0 || mode != "block" && mode != "warn" {
		return found, nil
	}
	args := append([]string{"log", "--patch", "--cc", "--text", "--format=", "--no-color", "--no-ext-diff", "--no-textconv"}, revs...)
	history, err := guardRead(ctx, dir, revs[0], args...)
	if err != nil {
		return nil, err
	}
	for _, f := range guard.Scan(history) {
		if f.Rule == guard.RuleSecrets && !slices.ContainsFunc(found, func(o guard.Finding) bool { return o.File == f.File && o.What == f.What }) {
			found = append(found, f)
		}
	}
	return found, nil
}

// guardRead is the output of a git command in dir, run to guard what.
func guardRead(ctx context.Context, dir, what string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, guardGitTimeout)
	defer cancel()
	// #nosec G204 -- fixed git subcommands; the refs come from git or orch, one argument each.
	cmd := exec.CommandContext(ctx, "git", append(slices.Clone(guard.GitAsStoredArgs), args...)...)
	cmd.Dir = dir
	cmd.Env = guard.ReadOnly(guard.NoMonitor(append(os.Environ(), guard.GitAsStored...)))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.Output()
	if err != nil {
		var exit *exec.ExitError
		if errors.As(err, &exit) {
			err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
		}
		return "", fmt.Errorf("reading %s for the pre-PR guard: %w", what, err)
	}
	return string(out), nil
}
