package project

import (
	"context"
	"errors"
	"fmt"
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
	read := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, guardGitTimeout)
		defer cancel()
		// #nosec G204 -- fixed git subcommands; the refs come from git or orch, one argument each.
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Dir = root
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		out, err := cmd.Output()
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				err = fmt.Errorf("%w: %s", err, strings.TrimSpace(string(exit.Stderr)))
			}
			return "", fmt.Errorf("reading %s for the pre-PR guard: %w", branch, err)
		}
		return string(out), nil
	}
	diff, err := read("diff", "--no-color", "--no-ext-diff", base+"..."+branch)
	if err != nil {
		return nil, nil, err
	}
	history, err := read("log", "--patch", "--cc", "--format=", "--no-color", "--no-ext-diff", base+".."+branch)
	if err != nil {
		return nil, nil, err
	}
	found := guard.Scan(diff, g.ProtectedPaths...)
	for _, f := range guard.Scan(history) {
		if f.Rule == guard.RuleSecrets && !slices.ContainsFunc(found, func(o guard.Finding) bool { return o.File == f.File && o.What == f.What }) {
			found = append(found, f)
		}
	}
	blocked, warned = guard.Sort(found, g.Mode)
	return blocked, warned, nil
}
