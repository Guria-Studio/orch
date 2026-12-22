package notify

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// TestProgressText pins the whole report: Go only (#625), so there is no
// Python capture, and the text is deterministic — no model, no clock.
func TestProgressText(t *testing.T) {
	tests := []struct {
		name string
		p    Progress
		want string
	}{
		{
			name: "a run under way",
			p: Progress{
				Done: 7, Total: 16,
				Running: []string{"F2.T1", "F2.T3"},
				Blocked: []BlockedTask{
					{ID: "F1.T4", Reason: "tests fail on main\nsee the log"},
					{ID: "F1.T5"},
				},
				SpendUSD: 1.4, EstimatedUSD: 0.35,
				ETA: 80*time.Minute + 20*time.Second, HasETA: true, ETAConfidence: "low",
				Budget: []ProviderBudget{{Provider: "claude", PctOfCap: 45.4}, {Provider: "codex", PctOfCap: 101, Capped: true}},
			},
			want: ":bar_chart: orch progress: 7/16 done\n" +
				"running (2): F2.T1, F2.T3\n" +
				"blocked (2):\n" +
				"  F1.T4 — tests fail on main\n" +
				"  F1.T5 — unknown\n" +
				"spend: $1.40 billed + ~$0.35 estimated\n" +
				"ETA: ~1h20m (low confidence)\n" +
				"budget: claude 45% of cap, codex capped\n",
		},
		{
			name: "nothing running, nothing blocked, no history, no budgets.yaml",
			p:    Progress{Done: 0, Total: 3, ETA: 25 * time.Minute, HasETA: true, ETAConfidence: "none"},
			want: ":bar_chart: orch progress: 0/3 done\n" +
				"running: none\n" +
				"blocked: none\n" +
				"spend: $0.00\n" +
				"ETA: ~25m (no history yet: default durations)\n",
		},
		{
			name: "nothing left to dispatch",
			p:    Progress{Done: 2, Total: 3, Blocked: []BlockedTask{{ID: "A", Reason: "x"}}, HasETA: true, ETAConfidence: "high"},
			want: ":bar_chart: orch progress: 2/3 done\n" +
				"running: none\n" +
				"blocked (1):\n" +
				"  A — x\n" +
				"spend: $0.00\n" +
				"ETA: nothing left to dispatch\n",
		},
		{
			name: "no estimate",
			p:    Progress{Done: 1, Total: 2, Running: []string{"B"}, ETA: 30 * time.Second},
			want: ":bar_chart: orch progress: 1/2 done\n" +
				"running (1): B\n" +
				"blocked: none\n" +
				"spend: $0.00\n" +
				"ETA: unknown\n",
		},
		{
			name: "under a minute",
			p:    Progress{Done: 1, Total: 2, ETA: 30 * time.Second, HasETA: true, ETAConfidence: "medium"},
			want: ":bar_chart: orch progress: 1/2 done\n" +
				"running: none\n" +
				"blocked: none\n" +
				"spend: $0.00\n" +
				"ETA: ~<1m (medium confidence)\n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ProgressText(tt.p); got != tt.want {
				t.Errorf("got\n%s\nwant\n%s", got, tt.want)
			}
		})
	}
}

// A long blocked list is cut, and says how many it left out and where they
// are: a report is a glance, not the task list.
func TestProgressTextCutsALongBlockedList(t *testing.T) {
	var blocked []BlockedTask
	for i := range 13 {
		blocked = append(blocked, BlockedTask{ID: fmt.Sprintf("T%02d", i), Reason: "r"})
	}
	got := ProgressText(Progress{Total: 13, Blocked: blocked})
	if !strings.Contains(got, "blocked (13):\n") || !strings.Contains(got, "  T09 — r\n") || strings.Contains(got, "T10") {
		t.Errorf("want the first ten blocked tasks only, got\n%s", got)
	}
	if want := "  … and 3 more: orch tasks --status blocked\n"; !strings.Contains(got, want) {
		t.Errorf("want %q in\n%s", want, got)
	}
}

// only_on_change compares Key: the counts, the tasks and the spend, not the
// ETA or the budget, which move with the clock alone.
func TestProgressKey(t *testing.T) {
	base := Progress{Done: 1, Total: 3, Running: []string{"B"}, Blocked: []BlockedTask{{ID: "C", Reason: "r"}}, SpendUSD: 0.5,
		ETA: time.Hour, HasETA: true, Budget: []ProviderBudget{{Provider: "claude", PctOfCap: 10}}}
	same := base
	same.ETA, same.Budget = 2*time.Hour, []ProviderBudget{{Provider: "claude", PctOfCap: 20}}
	if base.Key() != same.Key() {
		t.Errorf("the ETA or the budget changed the key: %q vs %q", base.Key(), same.Key())
	}
	for name, change := range map[string]func(*Progress){
		"done":    func(p *Progress) { p.Done = 2 },
		"total":   func(p *Progress) { p.Total = 4 },
		"running": func(p *Progress) { p.Running = []string{"D"} },
		"blocked": func(p *Progress) { p.Blocked = []BlockedTask{{ID: "C", Reason: "other"}} },
		"spend":   func(p *Progress) { p.SpendUSD = 0.75 },
		"est":     func(p *Progress) { p.EstimatedUSD = 0.1 },
	} {
		changed := base
		change(&changed)
		if changed.Key() == base.Key() {
			t.Errorf("a change of %s did not change the key %q", name, base.Key())
		}
	}
}

func TestProgressPostsTheText(t *testing.T) {
	rec := newRecorder(t, 0)
	n := &Notifier{SlackWebhook: rec.slackURL()}
	text := ProgressText(Progress{Done: 1, Total: 2})
	n.Progress(context.Background(), text)

	sent := rec.got()
	if len(sent) != 1 {
		t.Fatalf("posted %d times, want 1", len(sent))
	}
	if got := messageOf(t, sent[0]); got != strings.TrimSpace(text) {
		t.Errorf("sent %q, want %q", got, text)
	}
}
