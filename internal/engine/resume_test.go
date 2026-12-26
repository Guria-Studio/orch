package engine

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// TestSizeOfAttempt: the attempt's row keeps what it ran on, not the size of
// that route (F28, D3), which is read from the router: the task's own route
// first, then the ones it names, then any other.
func TestSizeOfAttempt(t *testing.T) {
	with := func(r model.RouteEntry, fallback, escalation string, failover ...string) model.RouteEntry {
		if fallback != "" {
			r.FallbackCLIModel = &fallback
		}
		if escalation != "" {
			r.EscalationModel = &escalation
		}
		r.Failover = failover
		return r
	}
	asking := func(r model.RouteEntry, effort, serviceTier string) model.RouteEntry {
		if effort != "" {
			r.Effort = &effort
		}
		if serviceTier != "" {
			r.ServiceTier = &serviceTier
		}
		return r
	}
	const claude, codex, pi, opencode = model.BackendClaude, model.BackendCodex, model.BackendPi, model.BackendOpencode
	routes := map[string]model.RouteEntry{
		"pi/qwen":     smallRoute(with(route(pi, "qwen3-coder", false), "qwen3", "claude/opus", "codex/gpt")),
		"claude/opus": with(route(claude, "opus", false), "", "", "pi/qwen"),
		"codex/gpt":   route(codex, "gpt-5.5", false),
		// The same models under keys that sort first, with the other size.
		"claude/a-small": smallRoute(route(claude, "opus", false)),
		"codex/a-small":  smallRoute(route(codex, "gpt-5.5", false)),
		// No task's route names these.
		"muse/a": smallRoute(route(model.BackendMuse, "spark", false)),
		"muse/b": route(model.BackendMuse, "spark", false),
		// Routes that run one model and differ in one thing.
		"codex/luna":       smallRoute(with(route(codex, "luna", false), "", "codex/luna-max", "codex/luna-high", "codex/luna-fast")),
		"codex/luna-max":   route(codex, "luna", true),
		"codex/luna-high":  asking(route(codex, "luna", false), "high", ""),
		"codex/luna-fast":  asking(route(codex, "luna", false), "", "priority"),
		"opencode/mimo":    smallRoute(with(route(opencode, "mimo", false), "mimo-pro", "opencode/pro")),
		"opencode/pro":     route(opencode, "mimo-pro", false),
		"opencode/glm-old": smallRoute(with(route(opencode, "glm", false), "glm-4", "", "opencode/glm-max")),
		"opencode/glm-max": asking(with(route(opencode, "glm", false), "glm-4", ""), "high", ""),
	}
	tests := []struct {
		name    string
		task    string
		attempt state.Attempt
		small   bool
	}{
		{"the task's own small route", "pi/qwen", state.Attempt{Backend: "pi", Model: "qwen3-coder"}, true},
		{"its fallback model", "pi/qwen", state.Attempt{Backend: "pi", Model: "qwen3"}, true},
		{"escalated from it to a normal route", "pi/qwen", state.Attempt{Backend: "claude", Model: "opus"}, false},
		{"failed over from it to a normal route", "pi/qwen", state.Attempt{Backend: "codex", Model: "gpt-5.5"}, false},
		{"the task's own normal route", "claude/opus", state.Attempt{Backend: "claude", Model: "opus"}, false},
		{"failed over from it to a small route", "claude/opus", state.Attempt{Backend: "pi", Model: "qwen3-coder"}, true},
		{"the fallback model of a failover route", "claude/opus", state.Attempt{Backend: "pi", Model: "qwen3"}, true},
		{"a route the task does not name, in key order", "claude/opus", state.Attempt{Backend: "muse", Model: "spark"}, true},

		{"one model on two tiers, the task's own", "codex/luna", state.Attempt{Backend: "codex", Model: "luna"}, true},
		{"escalated to the other tier", "codex/luna", state.Attempt{Backend: "codex", Model: "luna", Tier: "premium"}, false},
		{"failed over to the other effort", "codex/luna", state.Attempt{Backend: "codex", Model: "luna", Effort: "high"}, false},
		{"failed over to the other service tier", "codex/luna", state.Attempt{Backend: "codex", Model: "luna", ServiceTier: "priority"}, false},
		{"escalated to the model that is also the fallback", "opencode/mimo", state.Attempt{Backend: "opencode", Model: "mimo-pro"}, false},
		{"failed over to the fallback model of the other effort", "opencode/glm-old", state.Attempt{Backend: "opencode", Model: "glm-4", Effort: "high"}, false},

		// The router was edited in between.
		{"the own route's tier changed", "pi/qwen", state.Attempt{Backend: "pi", Model: "qwen3-coder", Tier: "premium"}, true},
		{"and it ran on the fallback model", "opencode/glm-old", state.Attempt{Backend: "opencode", Model: "glm-4", Effort: "low"}, true},
		{"a model no route has any more", "pi/qwen", state.Attempt{Backend: "pi", Model: "qwen2"}, false},
		{"that model on another backend", "pi/qwen", state.Attempt{Backend: "gemini", Model: "qwen3-coder"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.attempt.Tier == "" {
				tt.attempt.Tier = string(model.TierStandard)
			}
			s := &Scheduler{Routes: routes}
			size := s.sizeOfAttempt(task("C-1", 1, tt.task), tt.attempt)
			if got := (model.RouteEntry{TaskSize: size}).SmallTasks(); got != tt.small {
				t.Errorf("small = %v, want %v", got, tt.small)
			}
		})
	}
}

// TestARetryOfLeftWorkHasTheSizeOfTheRouteItRanOn: an attempt fails over, its
// orch dies during the verify, and the next one's verify fails. The retry goes
// back to the route the attempt ran on, with that route's size, not that of the
// task's own route.
func TestARetryOfLeftWorkHasTheSizeOfTheRouteItRanOn(t *testing.T) {
	normal := func(r model.RouteEntry) model.RouteEntry { return r }
	for _, tc := range []struct {
		name      string
		own, next func(model.RouteEntry) model.RouteEntry
		small     bool
	}{
		{"from a small route to a normal one", smallRoute, normal, false},
		{"from a normal route to a small one", normal, smallRoute, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			v := newBlockingVerifier()
			f := newCrashFixture(t, v)
			opus := tc.own(f.s.Routes["claude/opus"])
			opus.Failover = []string{"codex/gpt"}
			f.s.Routes = map[string]model.RouteEntry{"claude/opus": opus, "codex/gpt": tc.next(route(model.BackendCodex, "gpt-5.5", false))}
			f.s.Opts.PerProvider = map[string]int{"claude": 1, "codex": 1}
			f.s.Sems = NewSems(f.s.Opts.GlobalMax, f.s.Opts.PerProvider)
			codex := filepath.Join(filepath.Dir(f.fakeDir), "codex")
			write(t, filepath.Join(codex, "C-1.out"), codexOK)
			write(t, filepath.Join(codex, "C-1.sh"), "printf 'new\\n' > feature.txt\n")
			// claude is out of quota, so C-1 starts on its failover.
			f.s.exhausted[model.BackendClaude] = f.s.now().Add(time.Hour)
			f.dieDuringVerify(t, v)
			if a := f.attempts(t); len(a) != 1 || a[0].Backend != "codex" {
				t.Fatalf("attempts = %+v, want one on codex", a)
			}

			s, r := f.newRun(t, "run-2", &scriptedVerifier{answers: []string{"`make test` failed"}})
			ctx := context.Background()
			if err := r.reconcile(ctx, "startup"); err != nil {
				t.Fatal(err)
			}
			if n, err := s.Refill(ctx); err != nil || n != 1 {
				t.Fatalf("Refill = %d, %v; want the verify started", n, err)
			}
			if _, err := s.DrainWait(ctx, 30*time.Second); err != nil {
				t.Fatal(err)
			}
			q := s.RetryQueue()
			if len(q) != 1 || q[0].Route.Backend != model.BackendCodex || q[0].Route.CLIModel != "gpt-5.5" {
				t.Fatalf("%d retries, want one on the route the attempt ran on", len(q))
			}
			if got := q[0].Route.SmallTasks(); got != tc.small {
				t.Errorf("the retry is small = %v, want %v", got, tc.small)
			}
		})
	}
}
