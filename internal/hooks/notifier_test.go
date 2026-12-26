package hooks

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/notify"
)

// said records, in order, what was passed on and what was fired.
type said struct {
	lines  []string
	fired  []Payload
	events []string
}

func (s *said) fire(event string, p Payload) {
	s.lines = append(s.lines, "fire "+event)
	s.events = append(s.events, event)
	s.fired = append(s.fired, p)
}

func (s *said) note(what string) { s.lines = append(s.lines, what) }

func (s *said) Blocked(context.Context, string, string)        { s.note("Blocked") }
func (s *said) CIBlocked(context.Context, string, string, int) { s.note("CIBlocked") }
func (s *said) Stalled(context.Context, time.Duration, string) { s.note("Stalled") }
func (s *said) AgentStuck(context.Context, notify.AgentStuck)  { s.note("AgentStuck") }
func (s *said) Progress(context.Context, notify.Progress) bool {
	s.note("Progress")
	return false
}
func (s *said) ServerDown(context.Context, string, []string, string) { s.note("ServerDown") }
func (s *said) ServerBack(context.Context, string, time.Duration)    { s.note("ServerBack") }
func (s *said) HandedOver(context.Context, string, string, string, string, time.Duration) {
	s.note("HandedOver")
}
func (s *said) HandoverCapped(context.Context, string, int, []string) { s.note("HandoverCapped") }

func TestEachNotificationIsPassedOnAndThenFired(t *testing.T) {
	ctx := context.Background()
	base := Payload{Project: "proj", ProjectRoot: "/work/proj", RunID: "r-1"}
	with := func(f func(*Payload)) Payload { p := base; f(&p); return p }
	task := with(func(p *Payload) { p.TaskID = "T-1" })
	because := func(reason string) Payload {
		return with(func(p *Payload) { p.TaskID, p.Reason = "T-1", reason })
	}
	handed := func(cause string) Payload {
		return with(func(p *Payload) { p.TaskID, p.From, p.To, p.Reason = "T-1", "pi/a", "claude/b", cause })
	}
	for name, row := range map[string]struct {
		asked bool
		call  func(*Notifier)
		lines []string
		sent  []Payload
	}{
		"blocked": {call: func(n *Notifier) { n.Blocked(ctx, "T-1", "secret text") },
			lines: []string{"Blocked", "fire needs_attention"}, sent: []Payload{task}},
		"blocked on a question": {asked: true, call: func(n *Notifier) { n.Blocked(ctx, "T-1", "x") },
			lines: []string{"Blocked", "fire needs_attention"}, sent: []Payload{because("question")}},
		"CI blocked": {call: func(n *Notifier) { n.CIBlocked(ctx, "T-1", "https://x", 2) },
			lines: []string{"CIBlocked", "fire needs_attention"}, sent: []Payload{because("ci")}},
		"stalled": {call: func(n *Notifier) { n.Stalled(ctx, time.Hour, "T-9") },
			lines: []string{"Stalled", "fire needs_attention"},
			sent:  []Payload{with(func(p *Payload) { p.Reason = "stalled" })}},
		"agent silent": {call: func(n *Notifier) { n.AgentStuck(ctx, notify.AgentStuck{TaskID: "T-1", Doing: "rm"}) },
			lines: []string{"AgentStuck", "fire needs_attention"}, sent: []Payload{because("stalled")}},
		"agent looping": {call: func(n *Notifier) { n.AgentStuck(ctx, notify.AgentStuck{TaskID: "T-1", Looping: true}) },
			lines: []string{"AgentStuck", "fire needs_attention"}, sent: []Payload{because("looping")}},
		"capped": {call: func(n *Notifier) { n.HandoverCapped(ctx, "T-1", 3, []string{"T-0"}) },
			lines: []string{"HandoverCapped", "fire needs_attention"}, sent: []Payload{task}},
		"handed over": {call: func(n *Notifier) { n.HandedOver(ctx, "T-1", "pi/a", "claude/b", "verify", 1) },
			lines: []string{"HandedOver", "fire task_handed_over"}, sent: []Payload{handed("verify")}},
		"cut when stalled": {call: func(n *Notifier) { n.HandedOver(ctx, "T-1", "pi/a", "claude/b", "stalled", 1) },
			lines: []string{"HandedOver", "fire agent_cut", "fire task_handed_over"},
			sent:  []Payload{handed("stalled"), handed("stalled")}},
		"cut when looping": {call: func(n *Notifier) { n.HandedOver(ctx, "T-1", "pi/a", "claude/b", "looping", 1) },
			lines: []string{"HandedOver", "fire agent_cut", "fire task_handed_over"},
			sent:  []Payload{handed("looping"), handed("looping")}},
		"server down": {call: func(n *Notifier) { n.ServerDown(ctx, "http://h:1", []string{"a/b"}, "key") },
			lines: []string{"ServerDown", "fire server_down"},
			sent:  []Payload{with(func(p *Payload) { p.Server, p.Reason = "http://h:1", "key" })}},
		"server back": {call: func(n *Notifier) { n.ServerBack(ctx, "http://h:1", time.Minute) },
			lines: []string{"ServerBack", "fire server_back"},
			sent:  []Payload{with(func(p *Payload) { p.Server = "http://h:1" })}},
		"progress is no event": {call: func(n *Notifier) { n.Progress(ctx, notify.Progress{}) },
			lines: []string{"Progress"}},
	} {
		t.Run(name, func(t *testing.T) {
			s := &said{}
			row.call(Wrap(s, s.fire, base, func(context.Context, string) bool { return row.asked }))
			if !reflect.DeepEqual(s.lines, row.lines) {
				t.Errorf("did %q, want %q", s.lines, row.lines)
			}
			if !reflect.DeepEqual(s.fired, row.sent) {
				t.Errorf("sent %+v, want %+v", s.fired, row.sent)
			}
		})
	}
}

// A question is announced once, however the attempt that asked it ends.
func TestAQuestionIsAnnouncedOnce(t *testing.T) {
	ctx := context.Background()
	s := &said{}
	asked := true
	n := Wrap(s, s.fire, Payload{}, func(context.Context, string) bool { return asked })
	// A failed exit, then the block that buries the question.
	n.AttemptEnded(ctx, "T-1", true)
	asked = false
	n.Blocked(ctx, "T-1", "exit 1")
	if len(s.fired) != 1 || s.fired[0].Reason != "question" {
		t.Errorf("fired %+v", s.fired)
	}
	// The next attempt's block is its own.
	n.AttemptEnded(ctx, "T-1", true)
	n.Blocked(ctx, "T-1", "exit 1")
	if len(s.fired) != 2 || s.fired[1].Reason != "" {
		t.Errorf("fired %+v", s.fired)
	}
	// And one that was retried after asking is forgotten.
	asked = true
	n.AttemptEnded(ctx, "T-1", true)
	asked = false
	n.AttemptEnded(ctx, "T-1", false)
	n.Blocked(ctx, "T-1", "exit 1")
	if len(s.fired) != 4 {
		t.Errorf("fired %+v", s.fired)
	}
}
