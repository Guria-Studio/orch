package project_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/project"
)

type judgeLog struct {
	events []project.Event
	done   map[string]bool
}

// opinion adds a verify event of task with the judge's two answers, extra as
// the database gives it back.
func (l *judgeLog) opinion(t *testing.T, task, event string, attempt int, criterion, weakened string, findings ...string) {
	t.Helper()
	extra := map[string]any{"attempt": attempt, "judge": &contract.JudgeOpinion{Provider: "own", Model: "kev-latest", Answers: []contract.JudgeAnswer{
		{ID: "c1", Kind: contract.JudgeCriterion, Text: "the store loads\nrows", Answer: criterion},
		{ID: "weakened", Kind: contract.JudgeTests, Answer: weakened},
	}}}
	var list []contract.VerifyFinding
	for _, severity := range findings {
		list = append(list, contract.VerifyFinding{Severity: severity, Title: "x"})
	}
	if list != nil {
		extra["findings"] = list
	}
	l.add(t, task, event, extra)
}

func (l *judgeLog) add(t *testing.T, task, event string, extra map[string]any) {
	t.Helper()
	b, err := json.Marshal(extra)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]any
	if err := json.Unmarshal(b, &back); err != nil {
		t.Fatal(err)
	}
	l.events = append(l.events, project.Event{EventType: event, TaskID: task, Extra: back})
}

func (l *judgeLog) compare() (judge.Agreement, map[string]project.JudgeMark) {
	return project.CompareJudge(l.events, l.done, "own", "kev-latest")
}

func TestJudgeIsComparedWithWhatHappened(t *testing.T) {
	l := &judgeLog{done: map[string]bool{}}
	// Warned, and the reviewer blocked.
	l.opinion(t, "T1", "verify_failed", 1, "no", "no", "blocking")
	// A later attempt's opinion does not replace the first call.
	l.opinion(t, "T1", "verify_passed", 2, "yes", "no")
	l.done["T1"] = true
	// Clean, and CI failed.
	l.opinion(t, "T2", "verify_passed", 1, "yes", "no")
	l.add(t, "T2", "ci_failure_retry", nil)
	// Clean, and done without trouble.
	l.opinion(t, "T3", "verify_passed", 1, "yes", "no")
	l.done["T3"] = true
	// Warned over a test, and done without trouble.
	l.opinion(t, "T4", "verify_passed", 1, "yes", "yes")
	l.done["T4"] = true
	// Warned, and sent back.
	l.opinion(t, "T5", "verify_passed", 1, "no", "no")
	l.add(t, "T5", "operator_sent_back", nil)
	// Not finished: not counted.
	l.opinion(t, "T6", "verify_passed", 1, "no", "no")
	// No call: not counted, and the next opinion is the first call.
	l.opinion(t, "T7", "verify_passed", 1, "unsure", "not_seen")
	l.done["T7"] = true
	// Another model: apart.
	l.add(t, "T8", "verify_passed", map[string]any{"judge": &contract.JudgeOpinion{Provider: "own", Model: "clef",
		Answers: []contract.JudgeAnswer{{Kind: contract.JudgeTests, Answer: "yes"}}}})
	l.done["T8"] = true
	// A review that asked for nothing blocking is no problem.
	l.opinion(t, "T9", "verify_failed", 1, "yes", "no", "advisory")
	l.done["T9"] = true

	got, marks := l.compare()
	want := judge.Agreement{Compared: 6, Agreed: 4, Problems: 3, Warned: 2, Warnings: 3, Min: 20}
	if got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
	if m := marks["T1"]; m.Concern || m.Attempt != 2 {
		t.Errorf("the card shows the latest: %+v", m)
	}
	if m := marks["T4"]; !m.Concern || len(m.Reasons) != 1 || !strings.Contains(m.Reasons[0], "test") {
		t.Errorf("%+v", m)
	}
	if m := marks["T5"]; !m.Concern || len(m.Reasons) != 1 || m.Reasons[0] != "the store loads rows" {
		t.Errorf("%+v", m)
	}
}

func TestJudgeReasonsAreBounded(t *testing.T) {
	var answers []contract.JudgeAnswer
	for i := range 10 {
		answers = append(answers, contract.JudgeAnswer{Kind: contract.JudgeCriterion, Text: fmt.Sprintf("%d \x1b[31m%s", i, strings.Repeat("é", 500)), Answer: "no"})
	}
	l := &judgeLog{}
	l.add(t, "T1", "verify_passed", map[string]any{"judge": &contract.JudgeOpinion{Provider: "own", Model: "kev-latest", Answers: answers}})
	_, marks := l.compare()
	got := marks["T1"].Reasons
	if len(got) != 4 {
		t.Fatalf("%d reasons", len(got))
	}
	for _, r := range got {
		if len(r) > 200 || strings.ContainsRune(r, 0x1b) || !strings.Contains(r, "é") {
			t.Errorf("%q", r)
		}
	}
}

func TestJudgeBlockOfferAtItsEdges(t *testing.T) {
	// compared tasks: problems of them had a problem, warned of those were
	// warned about, and false are warnings on tasks that were fine.
	offer := func(compared, problems, warned, falseAlarms int) bool {
		l := &judgeLog{done: map[string]bool{}}
		for i := range compared {
			id := fmt.Sprintf("T%d", i)
			l.done[id] = true
			verdict := "yes"
			if i < warned || i >= problems && i < problems+falseAlarms {
				verdict = "no"
			}
			l.opinion(t, id, "verify_passed", 1, verdict, "no")
			if i < problems {
				l.add(t, id, "operator_sent_back", nil)
			}
		}
		got, _ := l.compare()
		return got.BlockOffer
	}
	for _, c := range []struct {
		compared, problems, warned, falseAlarms int
		want                                    bool
	}{
		{50, 10, 8, 2, true},
		{49, 10, 8, 2, false},
		{50, 9, 8, 0, false},
		{50, 10, 4, 0, false},
		{50, 10, 5, 0, true},
		{50, 10, 8, 3, false},
	} {
		if got := offer(c.compared, c.problems, c.warned, c.falseAlarms); got != c.want {
			t.Errorf("%+v: %v", c, got)
		}
	}
}
