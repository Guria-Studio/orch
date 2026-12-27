package project

// What the judge said against what happened (ARCH 009 *Data*), computed from
// the events, which are its only record.

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// EventOperatorSentBack is a person returning a task's work to its agent.
const EventOperatorSentBack = "operator_sent_back"

const (
	// minCompared is how many tasks it takes to say anything.
	minCompared = 20
	// What letting it block would take (ARCH 009).
	offerCompared = 50
	offerProblems = 10

	maxReasons = 4
	maxReason  = 200
)

// JudgeMark is what a card shows of a task's latest opinion.
type JudgeMark struct {
	Concern bool `json:"concern"`
	Attempt int  `json:"attempt"`
	// Reasons are the questions behind a concern: orch's words, or a
	// criterion's as plain data.
	Reasons []string `json:"reasons,omitempty"`
}

// JudgeReport is GET /api/judge.
type JudgeReport struct {
	judge.Status
	Tasks map[string]JudgeMark `json:"tasks"`
}

// JudgeReader is what the report reads of the state.
type JudgeReader interface {
	StatusReader
	AllEvents(ctx context.Context, n int) ([]Event, error)
}

// ReadJudge is the judge of the person on this machine for the project, its
// record and each task's mark. It sends nothing.
func ReadJudge(ctx context.Context, r JudgeReader, paths config.Paths) (JudgeReport, error) {
	out := JudgeReport{Tasks: map[string]JudgeMark{}}
	events, err := r.AllEvents(ctx, 0)
	if err != nil {
		return out, fmt.Errorf("read events: %w", err)
	}
	tasks, err := Runtime(ctx, r)
	if err != nil {
		return out, fmt.Errorf("read tasks: %w", err)
	}
	done := map[string]bool{}
	for _, t := range tasks {
		done[t.ID] = t.Status == model.StatusDone
	}
	var suggested config.Judge
	if res, err := config.Load(paths.ConfigYAML, paths.Root); err == nil {
		suggested = res.Config.Verify.Judge
	}
	now, err := judge.Resolve(ctx, paths.Root, suggested.Destination, suggested.Model)
	if err != nil {
		slog.Warn("the judge's personal files cannot be read", "err", err)
		now = judge.Current{}
	}
	out.Configured = judge.Configured{
		Destination: now.Choice.Destination, Model: now.Choice.Model, URL: now.Access.URL,
		On: now.Choice.On, Approved: now.Approved, KeySet: now.Access.Key != "",
	}
	out.Agreement, out.Tasks = CompareJudge(events, done, now.Choice.Destination, now.Choice.Model)
	return out, nil
}

// CompareJudge is how often the calls of destination and model agreed with
// what happened, and each task's latest call. A task counts by its first call:
// the later ones were shaped by feedback. It was a problem if, from then on,
// the reviewer blocked it, its CI failed or a person sent it back; fine if it
// reached done without any of those; otherwise it is not counted yet.
func CompareJudge(events []Event, done map[string]bool, destination, modelID string) (judge.Agreement, map[string]JudgeMark) {
	marks := map[string]JudgeMark{}
	calls, problem := map[string]bool{}, map[string]bool{}
	for _, e := range events {
		if o, ok := opinionOf(e); ok {
			concern, clean, reasons := callOf(o)
			if concern || clean {
				marks[e.TaskID] = JudgeMark{Concern: concern, Attempt: attemptOf(e), Reasons: reasons}
				if _, called := calls[e.TaskID]; !called && o.Provider == destination && o.Model == modelID {
					calls[e.TaskID] = concern
				}
			}
		}
		if _, called := calls[e.TaskID]; called && wentWrong(e) {
			problem[e.TaskID] = true
		}
	}
	a := judge.Agreement{Min: minCompared}
	for task, concern := range calls {
		bad := problem[task]
		if !bad && !done[task] {
			continue
		}
		a.Compared++
		if concern == bad {
			a.Agreed++
		}
		if concern {
			a.Warnings++
		}
		if bad {
			a.Problems++
			if concern {
				a.Warned++
			}
		}
	}
	a.BlockOffer = a.Compared >= offerCompared && a.Problems >= offerProblems &&
		a.Warned*2 >= a.Problems && a.Warned*5 >= a.Warnings*4
	return a, marks
}

// extraAs reads one of an event's extra values, however it was stored.
func extraAs(e Event, key string, into any) bool {
	v, ok := e.Extra[key]
	if !ok {
		return false
	}
	b, err := json.Marshal(v)
	return err == nil && json.Unmarshal(b, into) == nil
}

func opinionOf(e Event) (o contract.JudgeOpinion, ok bool) {
	if e.EventType != "verify_passed" && e.EventType != "verify_failed" {
		return o, false
	}
	return o, extraAs(e, "judge", &o)
}

func attemptOf(e Event) (n int) {
	extraAs(e, "attempt", &n)
	return n
}

func wentWrong(e Event) bool {
	switch e.EventType {
	case "ci_redispatch", "ci_failure_retry", "ci_blocked", EventOperatorSentBack:
		return true
	case "verify_failed":
		var findings []contract.VerifyFinding
		if !extraAs(e, "findings", &findings) {
			return false
		}
		for _, f := range findings {
			if f.Severity == "blocking" {
				return true
			}
		}
	}
	return false
}

// callOf reads an opinion as a call: concern is a criterion "no" or a test
// weakened "yes"; clean is every criterion "yes" and no test weakened. Anything
// else is neither.
func callOf(o contract.JudgeOpinion) (concern, clean bool, reasons []string) {
	clean, tests := true, false
	add := func(r string) {
		concern = true
		if len(reasons) < maxReasons {
			reasons = append(reasons, r)
		}
	}
	for _, a := range o.Answers {
		switch a.Kind {
		case contract.JudgeCriterion:
			if a.Answer == judge.No {
				add(plain(a.Text))
			}
			clean = clean && a.Answer == judge.Yes
		case contract.JudgeTests:
			if a.Answer == judge.Yes {
				add("it weakens a test")
			}
			tests = a.Answer == judge.No
		}
	}
	return concern, clean && tests && !concern, reasons
}

// plain is a criterion's text as one line of visible characters, cut short.
func plain(s string) string {
	s = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if unicode.IsGraphic(r) {
			return r
		}
		return ' '
	}, s)), " ")
	if len(s) <= maxReason {
		return s
	}
	n := maxReason
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// sentBack records that a person returned the task's work. The send-back is
// done by then, so a failed write is only said.
func (s Steer) sentBack(ctx context.Context, taskID string) {
	err := s.Backend.AppendEvent(ctx, "", state.Event{
		EventType: EventOperatorSentBack, TaskID: taskID, TS: state.FormatTS(time.Now()),
		Extra: map[string]any{"requested_by": s.Source},
	})
	if err != nil {
		slog.Warn("the send-back could not be recorded", "task", taskID, "err", err)
	}
}
