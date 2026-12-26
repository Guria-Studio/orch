package hooks

import (
	"context"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/notify"
)

// Next is what a run announces to: engine.Notifier, which this package cannot
// import.
type Next interface {
	Blocked(ctx context.Context, taskID, reason string)
	CIBlocked(ctx context.Context, taskID, prURL string, attempts int)
	Stalled(ctx context.Context, stalledFor time.Duration, waitingOn string)
	AgentStuck(ctx context.Context, a notify.AgentStuck)
	Progress(ctx context.Context, p notify.Progress) bool
	ServerDown(ctx context.Context, server string, routes []string, reason string)
	ServerBack(ctx context.Context, server string, waited time.Duration)
	HandedOver(ctx context.Context, task, from, to, cause string, after time.Duration)
	HandoverCapped(ctx context.Context, task string, count int, handed []string)
}

// Notifier passes each notification on to Next, first, and then fires the
// event's hooks. No title, reason text or log line goes to them.
type Notifier struct {
	Next
	fire  func(event string, p Payload)
	base  Payload
	asked func(ctx context.Context, taskID string) bool

	mu sync.Mutex
	// told are the tasks whose question was announced when their attempt
	// ended.
	told map[string]bool
}

// Wrap is next with hooks. fire is Runner.Fire, base the run's own fields,
// and asked says whether a task is blocked on its agent's question now.
func Wrap(next Next, fire func(string, Payload), base Payload, asked func(context.Context, string) bool) *Notifier {
	return &Notifier{Next: next, fire: fire, base: base, asked: asked, told: map[string]bool{}}
}

func (n *Notifier) task(event, taskID, reason string) {
	p := n.base
	p.TaskID, p.Reason = taskID, reason
	n.fire(event, p)
}

// AttemptEnded is called by the engine before it decides what an ended
// attempt means. After a failed one the question is announced here: what
// follows retries the task, or writes a failure over the question.
func (n *Notifier) AttemptEnded(ctx context.Context, taskID string, failed bool) {
	asked := failed && n.asked(ctx, taskID)
	n.mu.Lock()
	delete(n.told, taskID)
	if asked {
		n.told[taskID] = true
	}
	n.mu.Unlock()
	if asked {
		n.task(NeedsAttention, taskID, "question")
	}
}

// Blocked is needs_attention, with reason question for an agent's question.
func (n *Notifier) Blocked(ctx context.Context, taskID, reason string) {
	n.Next.Blocked(ctx, taskID, reason)
	n.mu.Lock()
	told := n.told[taskID]
	delete(n.told, taskID)
	n.mu.Unlock()
	if told {
		return
	}
	why := ""
	if n.asked(ctx, taskID) {
		why = "question"
	}
	n.task(NeedsAttention, taskID, why)
}

// CIBlocked is needs_attention.
func (n *Notifier) CIBlocked(ctx context.Context, taskID, prURL string, attempts int) {
	n.Next.CIBlocked(ctx, taskID, prURL, attempts)
	n.task(NeedsAttention, taskID, "ci")
}

// Stalled is needs_attention, of no task.
func (n *Notifier) Stalled(ctx context.Context, stalledFor time.Duration, waitingOn string) {
	n.Next.Stalled(ctx, stalledFor, waitingOn)
	n.task(NeedsAttention, "", "stalled")
}

// AgentStuck is needs_attention.
func (n *Notifier) AgentStuck(ctx context.Context, a notify.AgentStuck) {
	n.Next.AgentStuck(ctx, a)
	why := "stalled"
	if a.Looping {
		why = "looping"
	}
	n.task(NeedsAttention, a.TaskID, why)
}

// HandoverCapped is needs_attention.
func (n *Notifier) HandoverCapped(ctx context.Context, task string, count int, handed []string) {
	n.Next.HandoverCapped(ctx, task, count, handed)
	n.task(NeedsAttention, task, "")
}

// HandedOver is task_handed_over, and agent_cut too when the attempt was cut.
func (n *Notifier) HandedOver(ctx context.Context, task, from, to, cause string, after time.Duration) {
	n.Next.HandedOver(ctx, task, from, to, cause, after)
	p := n.base
	p.TaskID, p.From, p.To, p.Reason = task, from, to, cause
	if cause == "stalled" || cause == "looping" {
		n.fire(AgentCut, p)
	}
	n.fire(TaskHandedOver, p)
}

// ServerDown is server_down. server is already redacted.
func (n *Notifier) ServerDown(ctx context.Context, server string, routes []string, reason string) {
	n.Next.ServerDown(ctx, server, routes, reason)
	p := n.base
	p.Server, p.Reason = server, reason
	n.fire(ServerDown, p)
}

// ServerBack is server_back.
func (n *Notifier) ServerBack(ctx context.Context, server string, waited time.Duration) {
	n.Next.ServerBack(ctx, server, waited)
	p := n.base
	p.Server = server
	n.fire(ServerBack, p)
}
