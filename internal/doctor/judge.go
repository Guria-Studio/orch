package doctor

import (
	"context"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/judge"
)

// CheckJudge says what this person's judge is for the project at root, and
// what keeps it from being asked. It makes no request: `orch judge test` does.
func CheckJudge(ctx context.Context, root string, cfg config.Config) Check {
	const name = "verify.judge"
	now, err := judge.Resolve(ctx, root, cfg.Verify.Judge.Destination, cfg.Verify.Judge.Model)
	if err != nil {
		return Check{Name: name, Status: StatusWarn, Detail: "the judge's personal files cannot be read: " + err.Error()}
	}
	if !now.Choice.On {
		return Check{Name: name, Status: StatusSkip, Detail: "your judge is off for this project"}
	}
	destination := now.Choice.Destination
	detail := []string{fmt.Sprintf("%s through %s", approvals.Printable(now.Choice.Model), destination)}
	asked := cfg.Verify.Judge
	detail = append(detail, "limits: "+now.Limits(judge.Limits{ContextTokens: asked.ContextTokens, TimeoutS: asked.TimeoutS, MaxRequests: asked.MaxRequests}).String())
	var fix []string
	warn := false
	lacks := func(what, how string) {
		warn = true
		detail = append(detail, what)
		if how != "" {
			fix = append(fix, how)
		}
	}
	if !cfg.Verify.Enabled {
		lacks("verify.enabled is off, so it is never asked", "Set verify.enabled: true.")
	}
	if !cfg.Dispatch.WorktreeMode {
		lacks("dispatch.worktree_mode is off, so it is never asked",
			"Set dispatch.worktree_mode: true, where each task then runs in its own git worktree, or run with `orch run --worktree-mode`.")
	}
	info, _ := judge.Info(destination)
	if now.Access.URL == "" {
		lacks("no address for it", "Run `orch judge use "+destination+" --address URL`.")
	} else if !now.Approved {
		lacks("not approved for this project on this machine, so nothing is sent", "Run `orch approve judge`.")
	}
	if info.KeyRequired && now.Access.Key == "" {
		lacks("no key is set", "Run `orch judge key "+destination+"`.")
	}
	if strings.HasSuffix(now.Choice.Model, ":free") {
		lacks("the free model takes about 50 a day (1,000 after buying credits) and 20 a minute", "")
	}
	status := StatusOK
	if warn {
		status = StatusWarn
	}
	return Check{Name: name, Status: status, Detail: strings.Join(detail, "; "), Remediation: strings.Join(fix, " ")}
}
