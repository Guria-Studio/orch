package verify

// The judge (ARCH 009): a decision model asked beside the review. It is an
// opinion. Nothing here returns an error, fails the work or waits past its
// grace, and nothing it answers is run or shown to an agent.

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/judge"
)

// judgeGrace is how long the judge is waited for once the review is done.
const judgeGrace = 3 * time.Second

// JudgeSetup is who the judge of one verify is and what it may do.
type JudgeSetup struct {
	Destination, Model string
	Access             judge.Access
	// Approved: the person approved this destination, model and address.
	Approved bool
	// Refuse is why the engine will not have it asked, "" when it may be.
	Refuse judge.Failure
	// Tokens and MaxRequests bound what is sent.
	Tokens, MaxRequests int
	// CeilTokens and CeilRequests are Tokens and MaxRequests before anyone
	// lowered them: lowering never sends more. 0 is no ceiling.
	CeilTokens, CeilRequests int
	// Timeout bounds each request; Grace how long it is waited for after the
	// review, 0 for the default.
	Timeout, Grace time.Duration
}

// refused is why s sends nothing, "" when it may send.
func (s JudgeSetup) refused(req contract.VerifyRequest) judge.Failure {
	info, ok := judge.Info(s.Destination)
	switch {
	case s.Refuse != "":
		return s.Refuse
	case !ok || s.Access.URL == "":
		return judge.NoEndpoint
	case !s.Approved:
		return judge.NotApproved
	case info.KeyRequired && s.Access.Key == "":
		return judge.NoKey
	// No model judges its own work.
	case sameModel(req.Writer, req.WriterModel, s.Model):
		return judge.WroteTheTask
	}
	return ""
}

// judging is one verify's judge at work.
type judging struct {
	setup  JudgeSetup
	req    contract.VerifyRequest
	start  time.Time
	cancel context.CancelFunc
	ctx    context.Context
	done   chan judged
}

// judged is what the first requests gave: the answers, what was asked from,
// so that the findings can be asked about, and the tally.
type judged struct {
	in judgeInput
	tally
	answers []contract.JudgeAnswer
	partial bool
	// sent is how many requests asking about the change took.
	sent int
	// secretIn names what kept the judge from being asked.
	secretIn []string
}

// tally sums what the requests cost and keeps the first reason one failed.
type tally struct {
	failure  judge.Failure
	reported string
	tokens   int
	cost     float64
	priced   bool
}

func (t *tally) add(o tally) {
	if t.failure == "" {
		t.failure = o.failure
	}
	if t.reported == "" {
		t.reported = o.reported
	}
	// Held in bounds: an attempt's record must always serialise.
	// Each answer is already capped; this is the cap of an attempt's requests.
	const most = judge.MaxMaxRequests * judge.MaxTokens
	t.tokens = min(max(t.tokens, 0), most)
	t.tokens += min(max(o.tokens, 0), most-t.tokens)
	t.cost = min(t.cost+o.cost, judge.MaxMaxRequests*judge.MaxCostUSD)
	t.priced = t.priced || o.priced
}

// startJudge starts the judge of this verify; nil when it is off.
func (v Verifier) startJudge(ctx context.Context, req contract.VerifyRequest) *judging {
	if v.Judge == nil {
		return nil
	}
	setup := v.Judge(ctx)
	if setup == nil {
		return nil
	}
	j := &judging{setup: *setup, req: req, start: time.Now(), done: make(chan judged, 1)}
	j.ctx, j.cancel = context.WithTimeout(ctx, j.setup.Timeout)
	if why := j.setup.refused(req); why != "" {
		j.done <- judged{tally: tally{failure: why}}
		return j
	}
	go func() { j.done <- v.askJudge(j.ctx, j.setup, req) }()
	return j
}

// finish waits for the judge, asks it about the review's blocking findings and
// gives the opinion. reviewed: a review ran, so the wait from here is the
// grace; without one it is what is left of the timeout.
func (v Verifier) finish(ctx context.Context, j *judging, reviewed bool, findings []contract.VerifyFinding) *contract.JudgeOpinion {
	defer j.cancel()
	// A finding that holds a secret is "": not asked, and said so.
	var blocking []string
	held := false
	for _, f := range findings {
		if f.Severity != ci.SeverityBlocking {
			continue
		}
		text := f.File + ": " + f.Title
		if f.HoldsSecret || !guard.MaySendBesidesExamples(text) {
			text, held = "", true
		}
		blocking = append(blocking, text)
	}
	wait := j.setup.Timeout
	if reviewed {
		grace := j.setup.Grace
		if grace == 0 {
			grace = judgeGrace
		}
		wait = min(grace, wait)
		timer := time.AfterFunc(wait, j.cancel)
		defer timer.Stop()
	}
	// The findings' question has the same wait, from the same moment.
	after, stop := context.WithTimeout(ctx, wait)
	defer stop()

	var got judged
	select {
	case got = <-j.done:
	case <-j.ctx.Done():
		// Cancelled: its requests end now, and one that does not is left.
		select {
		case got = <-j.done:
		case <-time.After(time.Second):
			got = judged{tally: tally{failure: judge.TimedOut}}
		}
	}

	out := &contract.JudgeOpinion{Provider: j.setup.Destination, Model: j.setup.Model, Partial: got.partial}
	answers := got.answers
	switch {
	case len(blocking) == 0 || len(got.in.Files) == 0:
	// max_requests is all the attempt may send; with no place left the
	// findings are not asked about.
	case got.sent >= j.setup.MaxRequests:
		if len(answers) > 0 {
			answers = append(answers, unaskedFindings(blocking)...)
		}
	// Turned off or revoked while the review ran: nothing more is sent.
	case v.mayStillAsk(ctx, j):
		// Ranking for them counts in the same wait as asking.
		got.in.ctx = after
		p := planFindings(got.in, blocking)
		replies, t := askAll(after, j.setup, j.req, p.Requests)
		got.add(t)
		answers = append(answers, p.findingAnswers(blocking, replies)...)
		if after.Err() != nil && len(p.Requests) == 0 && len(answers) > 0 {
			answers = append(answers, unaskedFindings(blocking)...)
		}
	}
	if len(answers) > 0 && len(got.in.Files) > 0 {
		answers = append(answers, heldFindings(blocking)...)
	}
	if len(answers) == 0 && got.failure == "" && held {
		got.failure, got.secretIn = judge.HoldsSecret, []string{whereFinding}
	}
	switch {
	// An answer of the writer's own model counts for nothing.
	case sameModel(j.req.Writer, j.req.WriterModel, got.reported):
		out.Unavailable = string(judge.WroteTheTask)
	case len(answers) > 0:
		out.Answers = answers
	case got.failure != "":
		out.Unavailable = string(got.failure)
	default:
		out.Unavailable = string(judge.NothingToAsk)
	}
	if out.Unavailable == string(judge.HoldsSecret) {
		out.SecretIn = got.secretIn
	}
	out.ReportedModel, out.InputTokens = got.reported, got.tokens
	out.CostUSD, out.CostReported = got.cost, got.priced
	out.DurationS = time.Since(j.start).Round(time.Millisecond).Seconds()
	if out.Unavailable != "" {
		slog.Warn("verify: the judge gave no answer", "task", j.req.TaskID, "reason", out.Unavailable, "secret_in", strings.Join(out.SecretIn, ", "))
	}
	return out
}

func (v Verifier) mayStillAsk(ctx context.Context, j *judging) bool {
	now := v.Judge(ctx)
	return now != nil && now.Destination == j.setup.Destination && now.Model == j.setup.Model &&
		now.Access == j.setup.Access && now.refused(j.req) == ""
}

// askJudge reads the change and asks the judge about it.
func (v Verifier) askJudge(ctx context.Context, setup JudgeSetup, req contract.VerifyRequest) judged {
	nothing := func(why judge.Failure, err error) judged {
		if err != nil {
			slog.Warn("verify: the change could not be read for the judge", "task", req.TaskID, "err", err)
		}
		if ctx.Err() != nil {
			why = judge.TimedOut
		}
		return judged{tally: tally{failure: why}}
	}
	in, why, err := v.judgeInput(ctx, setup, req)
	if why != "" || err != nil {
		got := nothing(why, err)
		got.secretIn = in.secretIn
		return got
	}
	in.ctx = ctx
	p := planJudge(in)
	if len(p.Requests) == 0 {
		return nothing(judge.NothingToAsk, nil)
	}
	replies, t := askAll(ctx, setup, req, p.Requests)
	answers, partial := p.answers(replies)
	sent := len(p.Requests)
	if p.full {
		sent = setup.MaxRequests
	}
	return judged{in: in, sent: sent, tally: t, answers: answers, partial: partial}
}

// What is said to hold a secret, besides the fields of judgeInput.
const (
	whereProtected = "a secret or protected file"
	whereFinding   = "a review finding"
)

// judgeInput is what the judge is shown: what the reviewer may get, under the
// rule of Open Code Review's copy. A secret anywhere means nothing is sent.
func (v Verifier) judgeInput(ctx context.Context, setup JudgeSetup, req contract.VerifyRequest) (judgeInput, judge.Failure, error) {
	in := judgeInput{Title: req.Title, Tokens: setup.Tokens, MaxRequests: setup.MaxRequests, CeilTokens: setup.CeilTokens, CeilRequests: setup.CeilRequests}
	c, err := change(ctx, req.Dir, v.baseRef(ctx, req.Dir), v.own.from)
	if err != nil {
		return in, judge.NothingToAsk, err
	}
	if slices.ContainsFunc(c.added, func(f changedFile) bool { return secretPath(f.name, v.Protected) }) {
		in.secretIn = []string{whereProtected}
		return in, judge.HoldsSecret, nil
	}
	diff, err := c.text(ctx, req.Dir)
	if err != nil {
		return in, judge.NothingToAsk, err
	}
	all, err := c.screened(ctx, req.Dir)
	if err != nil {
		return in, judge.NothingToAsk, err
	}
	// The section as the task found it: a task does not write its own questions.
	b := &baseFiles{ctx: ctx, dir: req.Dir, rev: c.base, protected: v.Protected, from: v.checkout(ctx, req.Dir)}
	spec := b.spec(v.SpecRoot, req.SpecRef)
	in.Criteria = criteriaOf(spec)
	if len(in.Criteria) == 0 {
		in.Criteria = criteriaOf(req.Description)
	}
	// Everything that any of it is taken from, as written: a secret cut in the
	// middle is no longer recognised and its first characters would go.
	names := make([]string, len(c.files))
	for i, f := range c.files {
		names[i] = f.name
	}
	for _, field := range []struct {
		name  string
		texts []string
	}{
		{"title", []string{req.Title}}, {"description", []string{req.Description}}, {"spec section", []string{spec}},
		{"file names", names}, {"diff", []string{all}},
	} {
		if !guard.MaySendBesidesExamples(field.texts...) {
			in.secretIn = append(in.secretIn, field.name)
		}
	}
	// The criteria come from the texts above; alone, joining made it.
	if len(in.secretIn) == 0 && !guard.MaySendBesidesExamples(in.Criteria...) {
		in.secretIn = []string{"criteria"}
	}
	if len(in.secretIn) > 0 {
		return in, judge.HoldsSecret, nil
	}
	parts := splitDiff(diff)
	if len(parts) != len(c.files) {
		return in, judge.NothingToAsk, errors.New("the diff's files do not match its list")
	}
	for i, f := range c.files {
		if keptFromOCR(f.name, v.Protected) || strings.ContainsRune(parts[i], 0) {
			in.Left = append(in.Left, f.name)
			continue
		}
		in.Files = append(in.Files, judgeFile{Name: f.name, Diff: parts[i]})
	}
	return in, "", nil
}

// splitDiff is a `git diff` file by file, in its order. A line of a file's
// content starts with +, - or a space, so only git's headers start so.
func splitDiff(diff string) []string {
	const head = "diff --git "
	if !strings.HasPrefix(diff, head) {
		return nil
	}
	parts := strings.Split(diff, "\n"+head)
	for i := range parts {
		if i > 0 {
			parts[i] = head + parts[i]
		}
		if i < len(parts)-1 {
			parts[i] += "\n"
		}
	}
	return parts
}

// askAll sends the requests together; replies[i] is nil when request i gave no
// answer.
func askAll(ctx context.Context, setup JudgeSetup, req contract.VerifyRequest, requests []judgeRequest) ([]map[string]float64, tally) {
	replies, each := make([]map[string]float64, len(requests)), make([]tally, len(requests))
	to := judge.To(setup.Destination, setup.Model, setup.Access)
	var wg sync.WaitGroup
	for i, r := range requests {
		wg.Add(1)
		go func() {
			defer wg.Done()
			one, cancel := context.WithTimeout(ctx, setup.Timeout)
			defer cancel()
			reply, err := judge.Ask(one, to, r.State, r.Questions)
			t := tally{reported: reply.Model, tokens: reply.InputTokens, cost: reply.CostUSD, priced: reply.CostReported}
			switch {
			case err == nil && !sameModel(req.Writer, req.WriterModel, reply.Model):
				replies[i] = reply.Answers
			case err == nil:
				t.failure = judge.WroteTheTask
			default:
				if !errors.As(err, &t.failure) {
					t.failure = judge.Down
				}
			}
			each[i] = t
		}()
	}
	wg.Wait()
	var sum tally
	for _, t := range each {
		sum.add(t)
	}
	return replies, sum
}
