package engine

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

const fromProjectTask = `{"id":"T-1","phase":1,"title":"t","model":"claude/haiku","status":"todo","dependencies":[],"estimateHours":1,"files":[],"specRef":""}`

// openFixtureProject writes a one-task project answered by the fake claude
// and opens it the way `orch run` does.
func openFixtureProject(t *testing.T, tasksJSON, configYAML string) *project.Project {
	t.Helper()
	root := t.TempDir()
	for rel, body := range map[string]string{
		"tasks.json":                      tasksJSON,
		".orchestrator/config.yaml":       configYAML,
		".orchestrator/model_router.yaml": "claude/haiku:\n  backend: claude\n  cli_model: claude-haiku-4-5\n  tier: cheap\n",
		"fake/claude/_default.out":        `{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0,"usage":{"input_tokens":1,"output_tokens":1}}`,
		"scripts/task-start.sh":           "#!/bin/sh\nexit 0\n",
		"scripts/task-finish.sh":          "#!/bin/sh\nexit 0\n",
	} {
		p := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		// #nosec G306 -- the fixture's task scripts must be executable.
		if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(FakeProviderEnv, filepath.Join(root, "fake"))
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := project.Open(context.Background(), paths)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = p.Close() })
	return p
}

// #550: engine.FromProject is the run's wiring. From an opened project it
// seeds the database, starts the queue from the database's statuses, and
// Start walks the DAG through the project's backend to the end.
func TestFromProjectRunsTheDAG(t *testing.T) {
	ctx := context.Background()
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`, "concurrency:\n  global_max: 1\n")
	var stderr bytes.Buffer
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, Isolated: true, RunID: "run-fp", Stderr: &stderr})
	if err != nil {
		t.Fatalf("FromProject: %v", err)
	}
	if r.RunID != "run-fp" || r.Notifier == nil || r.Queue == nil || len(r.Tasks) != 1 {
		t.Fatalf("run = %+v, want run-fp with a notifier, a queue and the one task", r)
	}
	code, err := r.Start(ctx)
	if err != nil || code != 0 {
		t.Fatalf("Start = %d, %v; stderr:\n%s", code, err, stderr.String())
	}
	tasks, err := p.Tasks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tasks[0].Status != model.StatusDone {
		t.Errorf("T-1 = %s after the run, want done", tasks[0].Status)
	}
	run, err := p.Backend.LatestRun(ctx)
	if err != nil || run.RunID != "run-fp" {
		t.Errorf("latest run = %+v, %v; want run-fp", run, err)
	}
	// How it ended is the last thing in its log (F26.1.T2).
	events, err := p.Backend.AllEvents(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	ended := 0
	for _, e := range events {
		if e.EventType == EventRunEnded {
			ended++
		}
	}
	if ended != 1 {
		t.Fatalf("run_ended was written %d times, want 1: %+v", ended, events)
	}
	last := events[len(events)-1]
	if last.EventType != EventRunEnded || last.RunID != "run-fp" || last.TaskID != "" || last.Backend != "" ||
		last.Extra["reason"] != "finished" || last.Extra["detail"] != "" {
		t.Errorf("last event = %+v, want run-fp's run_ended with finished and no detail", last)
	}
}

// The queue starts from what the database says, not from tasks.json's seed:
// a task the database has as done is not dispatched again.
func TestFromProjectHydratesTheQueue(t *testing.T) {
	ctx := context.Background()
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`, "concurrency:\n  global_max: 1\n")
	if err := p.Backend.Bootstrap(ctx, []model.Task{{ID: "T-1", Status: model.StatusDone}}); err != nil {
		t.Fatal(err)
	}
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, Isolated: true, Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := r.Queue.Status("T-1"); got != model.StatusDone {
		t.Errorf("queue has T-1 as %s, want the database's done", got)
	}
}

// No tasks is ErrNoTasks, for the CLI to word with its planning steps.
func TestFromProjectWithNoTasks(t *testing.T) {
	p := openFixtureProject(t, `{"tasks":[]}`, "concurrency:\n  global_max: 1\n")
	if _, err := FromProject(context.Background(), p, RunOptions{Mode: ModeAuto}); !errors.Is(err, ErrNoTasks) {
		t.Errorf("err = %v, want ErrNoTasks", err)
	}
}

// Worktree mode needs a base to branch from: refused before anything starts.
func TestFromProjectRefusesWorktreesWithoutARepository(t *testing.T) {
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`, "dispatch:\n  worktree_mode: true\n")
	_, err := FromProject(context.Background(), p, RunOptions{Mode: ModeAuto, Stderr: &bytes.Buffer{}})
	if err == nil || !strings.Contains(err.Error(), "cannot start: each task works on its own git branch") {
		t.Errorf("err = %v, want the base-branch refusal", err)
	}
}

// vcs.auto_pr without worktrees has no branch to open a PR from. The refusal
// comes before the run is recorded: its row would never end.
func TestFromProjectRefusesAutoPRWithoutWorktrees(t *testing.T) {
	ctx := context.Background()
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`, "vcs:\n  auto_pr: true\n")
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Start(ctx); err == nil || !strings.Contains(err.Error(), "vcs.auto_pr needs dispatch.worktree_mode") {
		t.Errorf("Start err = %v, want the auto_pr refusal", err)
	}
	if run, err := p.Backend.LatestRun(ctx); !errors.Is(err, state.ErrNoRuns) {
		t.Errorf("latest run = %+v, %v; want none for a refused run", run, err)
	}
}

// progressRun is a real run over a project (FromProject, Start) whose one
// provider is turned off, so every task waits, nothing is spawned and only
// the clock moves: 30 seconds a tick. at runs every tick; at five and a half
// minutes the tasks are marked done, which ends the run. It returns what the
// webhook got and what the run printed.
func progressRun(t *testing.T, progressYAML string, opts RunOptions, before func(p *project.Project), at func(p *project.Project, elapsed time.Duration)) (posts []string, out string) {
	t.Helper()
	hook := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var msg struct {
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Errorf("webhook body: %v", err)
		}
		if strings.Contains(msg.Text, "orch progress:") {
			posts = append(posts, msg.Text)
		}
	}))
	t.Cleanup(hook.Close)

	ctx := context.Background()
	second := strings.Replace(fromProjectTask, "T-1", "T-2", 1)
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+","+second+`]}`,
		"concurrency:\n  global_max: 1\nnotifications:\n  slack_webhook: "+hook.URL+"\n"+progressYAML)
	if err := p.Backend.SetProviderState(ctx, "claude", true, "the test holds it", time.Now()); err != nil {
		t.Fatal(err)
	}
	var printed bytes.Buffer
	opts.Mode, opts.In, opts.Out, opts.Stderr = ModeAuto, strings.NewReader(""), &printed, &bytes.Buffer{}
	r, err := FromProject(ctx, p, opts)
	if err != nil {
		t.Fatal(err)
	}
	if before != nil {
		before(p)
	}

	start := time.Now()
	now := start
	r.now = func() time.Time { return now }
	r.sleep = func(time.Duration) {
		now = now.Add(30 * time.Second)
		if at != nil {
			at(p, now.Sub(start))
		}
		if now.Sub(start) == 5*time.Minute+30*time.Second {
			for _, task := range r.Tasks {
				if err := p.Backend.Transition(ctx, task.ID, model.StatusDone, state.Note{Author: "test"}); err != nil {
					t.Errorf("finishing %s: %v", task.ID, err)
				}
			}
		}
		if now.Sub(start) > time.Hour {
			t.Fatal("the run did not end once its tasks were done")
		}
	}
	if code, err := r.Start(ctx); err != nil || code != 0 {
		t.Fatalf("Start = %d, %v", code, err)
	}
	return posts, printed.String()
}

const progressEveryMinute = "  progress:\n    enabled: true\n    every_min: 1\n"

// rewriteConfig swaps from for to in the project's config.yaml, with a
// modification time of its own so the change is seen inside one filesystem
// tick.
func rewriteConfig(t *testing.T, p *project.Project, from, to string) {
	t.Helper()
	body, err := os.ReadFile(p.Paths.ConfigYAML)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), from) {
		t.Fatalf("config.yaml lacks %q:\n%s", from, body)
	}
	writeProgressConfig(t, p.Paths.ConfigYAML, strings.Replace(string(body), from, to, 1), time.Now().Add(time.Hour))
}

// A run with the report on sends it to the webhook and prints the same text,
// every minute until it ends. No terminal is involved: consent is the key,
// not a person at the keyboard (#625).
func TestARunSendsTheProgressReport(t *testing.T) {
	posts, out := progressRun(t, progressEveryMinute, RunOptions{}, nil, nil)
	if len(posts) < 5 {
		t.Fatalf("webhook got %d reports in five and a half minutes, want one a minute", len(posts))
	}
	if !strings.HasPrefix(posts[0], ":bar_chart: orch progress: 0/2 done\nrunning: none\nblocked: none\n") {
		t.Errorf("report = %q", posts[0])
	}
	if out != strings.Join(posts, "\n")+"\n" {
		t.Errorf("the run printed\n%s\nand the webhook got\n%s", out, strings.Join(posts, "\n"))
	}
}

// Turned off in config.yaml while the run goes: the two reports before it
// and no more.
func TestARunFollowsTheProgressSwitch(t *testing.T) {
	posts, _ := progressRun(t, progressEveryMinute, RunOptions{}, nil, func(p *project.Project, elapsed time.Duration) {
		if elapsed == 2*time.Minute+30*time.Second {
			rewriteConfig(t, p, "enabled: true", "enabled: false")
		}
	})
	if len(posts) != 2 {
		t.Errorf("webhook got %d reports, want the 2 before it was turned off", len(posts))
	}
}

// Turned off after the run read its config and before its loop started,
// which preflight and the run lock make seconds wide: never sent.
func TestARunSeesAnOffWrittenBeforeItsLoopStarts(t *testing.T) {
	posts, out := progressRun(t, progressEveryMinute, RunOptions{}, func(p *project.Project) {
		rewriteConfig(t, p, "enabled: true", "enabled: false")
	}, nil)
	if len(posts) != 0 || out != "" {
		t.Errorf("webhook got %d reports and the run printed %q; want nothing after an off", len(posts), out)
	}
}

// The ETA is of what this run will do: --only and --max-tasks narrow it.
func TestTheProgressETAFollowsTheRunsFlags(t *testing.T) {
	tests := []struct {
		name string
		opts RunOptions
		want string
	}{
		{"every task", RunOptions{}, "ETA: ~20m "},
		{"--only one of them", RunOptions{Only: "T-1"}, "ETA: ~10m "},
		{"--max-tasks 1", RunOptions{MaxTasks: 1}, "ETA: ~10m "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			posts, _ := progressRun(t, progressEveryMinute, tt.opts, nil, nil)
			if len(posts) == 0 || !strings.Contains(posts[0], tt.want) {
				t.Errorf("reports = %q, want the first with %q", posts, tt.want)
			}
		})
	}
}

// Only the project's own run reports: not `orch bench`'s isolated copy, nor
// curate's one task, whatever the project's config says.
func TestOnlyTheProjectsOwnRunReportsProgress(t *testing.T) {
	var tf struct{ Tasks []model.Task }
	if err := json.Unmarshal([]byte(`{"tasks":[`+strings.Replace(fromProjectTask, "T-1", "C-1", 1)+`]}`), &tf); err != nil {
		t.Fatal(err)
	}
	for name, opts := range map[string]RunOptions{
		"bench":  {Isolated: true},
		"curate": {Tasks: tf.Tasks},
	} {
		t.Run(name, func(t *testing.T) {
			posts, out := progressRun(t, progressEveryMinute, opts, nil, nil)
			if len(posts) != 0 || out != "" {
				t.Errorf("webhook got %q and the run printed %q, want no report", posts, out)
			}
		})
	}
}

// The time a task has run comes off the ETA; past its estimate there is no
// figure left to give, which is not "nothing left".
func TestTheProgressETAShrinksWhileATaskRuns(t *testing.T) {
	ctx := context.Background()
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`, "")
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, Out: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	reporter := r.progressReporter(&Scheduler{Queue: r.Queue, dispatchedIDs: map[string]bool{}}, nil)
	if err := p.Backend.Transition(ctx, "T-1", model.StatusInProgress, state.Note{Author: "test"}); err != nil {
		t.Fatal(err)
	}
	rows, err := p.Backend.Tasks(ctx, state.TaskFilter{IDs: []string{"T-1"}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows = %v, %v", rows, err)
	}
	started, ok := state.ParseTS(rows[0].StartedAt)
	if !ok {
		t.Fatalf("started_at = %q", rows[0].StartedAt)
	}
	for _, tt := range []struct {
		ran, want time.Duration
		overdue   bool
	}{{0, 10 * time.Minute, false}, {4 * time.Minute, 6 * time.Minute, false}, {15 * time.Minute, 0, true}} {
		got, err := reporter.Build(ctx, started.Add(tt.ran))
		if err != nil {
			t.Fatal(err)
		}
		if got.ETA != tt.want || got.Overdue != tt.overdue {
			t.Errorf("after %v: ETA %v, overdue %v; want %v, %v", tt.ran, got.ETA, got.Overdue, tt.want, tt.overdue)
		}
	}
}

// Under --task-locks several runs report on one project to one channel, so
// each report names the run whose ETA it gives. A run on its own does not.
func TestAProgressReportNamesItsRunUnderTaskLocks(t *testing.T) {
	posts, _ := progressRun(t, progressEveryMinute, RunOptions{TaskLocks: true, RunID: "1a2b3c4d-5e6f-4000-8000-000000000000"}, nil, nil)
	if len(posts) == 0 || !strings.HasPrefix(posts[0], ":bar_chart: orch progress: 0/2 done (run 1a2b3c4d)\n") {
		t.Errorf("reports = %q, want them to name the run", posts)
	}
}

// With --max-tasks the ETA counts down as tasks finish: the allowance left is
// what this run may still start, plus what it started and has not finished.
func TestTheProgressETACountsDownUnderMaxTasks(t *testing.T) {
	ctx := context.Background()
	var defs []string
	for _, id := range []string{"T-1", "T-2", "T-3", "T-4"} {
		defs = append(defs, strings.Replace(fromProjectTask, "T-1", id, 1))
	}
	p := openFixtureProject(t, `{"tasks":[`+strings.Join(defs, ",")+`]}`, "concurrency:\n  global_max: 1\n")
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, MaxTasks: 2, Out: &bytes.Buffer{}, Stderr: &bytes.Buffer{}})
	if err != nil {
		t.Fatal(err)
	}
	s := &Scheduler{Queue: r.Queue, dispatchedIDs: map[string]bool{}}
	reporter := r.progressReporter(s, nil)
	move := func(id string, to model.Status) {
		t.Helper()
		if err := p.Backend.Transition(ctx, id, to, state.Note{Author: "test"}); err != nil {
			t.Fatal(err)
		}
		if to == model.StatusInProgress {
			s.dispatchedIDs[id] = true
		}
	}
	// The run's clock stands still: what a task has run for is another test's.
	now := time.Now().Truncate(time.Second)
	wantETA := func(when string, want time.Duration) {
		t.Helper()
		got, err := reporter.Build(ctx, now)
		if err != nil {
			t.Fatal(err)
		}
		if !got.HasETA || got.ETA != want {
			t.Errorf("%s: ETA = %v (known %v), want %v", when, got.ETA, got.HasETA, want)
		}
	}
	wantETA("nothing started", 20*time.Minute)
	move("T-1", model.StatusInProgress)
	wantETA("one running", 20*time.Minute)
	move("T-1", model.StatusDone)
	wantETA("one done", 10*time.Minute)
	move("T-2", model.StatusInProgress)
	wantETA("the last one running", 10*time.Minute)
	move("T-2", model.StatusTodo)
	wantETA("its retry waiting", 10*time.Minute)
	move("T-2", model.StatusInProgress)
	move("T-2", model.StatusDone)
	wantETA("both done, two never to start", 0)
}

// #1002: the verify knows which providers the operator turned off. With the
// only other one off, the work goes unreviewed and says so.
func TestFromProjectTellsTheVerifyWhichProvidersAreOff(t *testing.T) {
	ctx := context.Background()
	p := openFixtureProject(t, `{"tasks":[`+fromProjectTask+`]}`,
		"concurrency:\n  global_max: 1\ndispatch:\n  worktree_mode: true\n  base_branch: main\nverify:\n  enabled: true\n  review: true\n")
	root := p.Paths.Root
	bin := t.TempDir()
	for path, body := range map[string]string{
		filepath.Join(root, "fake/claude/_default.sh"): "echo work > work.txt\n",
		filepath.Join(root, ".gitignore"):              ".orchestrator/\nfake/\n",
		// Never run: the fake answers for it. It only has to be installed.
		filepath.Join(bin, "gemini"): "#!/bin/sh\nexit 1\n",
	} {
		// #nosec G306 -- a stub that must be executable, in the test's temp dir.
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, tool := range []string{"git", "sh"} {
		path, err := exec.LookPath(tool)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(path, filepath.Join(bin, tool)); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}, {"add", "."}, {"commit", "-qm", "base"}} {
		gitRun(t, root, args...)
	}
	if err := p.Backend.SetProviderState(ctx, "gemini", true, "", time.Now()); err != nil {
		t.Fatal(err)
	}

	var stderr bytes.Buffer
	r, err := FromProject(ctx, p, RunOptions{Mode: ModeAuto, NoPush: true, Stderr: &stderr})
	if err != nil {
		t.Fatal(err)
	}
	if code, err := r.Start(ctx); err != nil || code != 0 {
		t.Fatalf("Start = %d, %v; stderr:\n%s", code, err, stderr.String())
	}
	events, err := p.Backend.AllEvents(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	const want = "no provider other than claude, which wrote the task, is installed and turned on to review it"
	i := slices.IndexFunc(events, func(e state.Event) bool { return e.EventType == EventVerifyPassed })
	if i < 0 {
		t.Fatalf("no %s event; stderr:\n%s", EventVerifyPassed, stderr.String())
	}
	if got := events[i].Extra["review_unavailable"]; got != want {
		t.Errorf("review_unavailable = %v, want %q", got, want)
	}
}
