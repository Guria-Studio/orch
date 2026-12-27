package engine

// The judge of a run (ARCH 009): who it is comes from the person's own files,
// read at each verify, so that turning it off or revoking it stops it at once.
// The project's config only tunes how much is sent and how long it waits.

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/verify"
)

// judgeBackend is the judge's name in spend rows and budgets.yaml.
const judgeBackend = "judge"

// judgeSetup is the Verifier's Judge. It says once who is asked, or how to
// approve.
func judgeSetup(root string, cfg config.Judge, gate *budget.Gate, warnings io.Writer) func(context.Context) *verify.JudgeSetup {
	setup := func(ctx context.Context) *verify.JudgeSetup {
		c, err := judge.Resolve(ctx, root, cfg.Destination, cfg.Model)
		if err != nil {
			slog.Warn("verify: the judge's personal files cannot be used; it is off", "err", err)
			return nil
		}
		if !c.Choice.On {
			return nil
		}
		limits := c.Limits(judge.Limits{ContextTokens: cfg.ContextTokens, TimeoutS: cfg.TimeoutS, MaxRequests: cfg.MaxRequests})
		ceiling := c.Limits(judge.Limits{})
		s := &verify.JudgeSetup{
			CeilTokens: ceiling.ContextTokens, CeilRequests: ceiling.MaxRequests,
			Destination: c.Choice.Destination, Model: c.Choice.Model, Access: c.Access, Approved: c.Approved,
			Tokens: limits.ContextTokens, MaxRequests: limits.MaxRequests, Timeout: time.Duration(limits.TimeoutS) * time.Second,
		}
		if gate == nil {
			return s
		}
		if d, err := gate.CanDispatch(ctx, judgeBackend); err != nil || !d.OK {
			if err != nil {
				slog.Warn("verify: the judge's budget cannot be read; it is not asked", "err", err)
			}
			s.Refuse = judge.OverQuota
		}
		return s
	}
	if s := setup(context.Background()); s != nil {
		if s.Approved {
			_, _ = fmt.Fprintf(warnings, "judge: %s is asked for an opinion through %s; it blocks nothing\n", s.Model, s.Destination)
		} else {
			_, _ = fmt.Fprintln(warnings, "judge: on but not approved for this project, so nothing is sent; run orch approve judge")
		}
	}
	return setup
}

// recordOpinionSpend writes what an opinion cost, from the supervising
// goroutine as the review's row is. One that asked nothing cost nothing.
func (s *Scheduler) recordOpinionSpend(ctx context.Context, d Dispatch, attempt int, o *contract.JudgeOpinion) {
	if o == nil || o.InputTokens == 0 && !o.CostReported && len(o.Answers) == 0 {
		return
	}
	b, ok := s.Backend.(interface {
		RecordSpend(context.Context, state.Spend) error
	})
	if !ok {
		return
	}
	row := state.Spend{
		TS: utcSecond(s.now()), TaskID: state.JudgeSpendID(d.Req.TaskID, attempt), Backend: judgeBackend, Model: o.Model,
		TokensIn: o.InputTokens, CostUSD: o.CostUSD, DurationS: o.DurationS, Attempt: attempt,
	}
	if err := b.RecordSpend(ctx, row); err != nil {
		s.logger().Error("recording what the judge cost failed", "task", d.Req.TaskID, "err", err)
	}
}
