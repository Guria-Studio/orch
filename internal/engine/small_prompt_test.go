package engine

import (
	"bytes"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// twoTaskSpec is a spec with two tasks: the prompt of a small one carries its
// own section and nothing of its neighbour's.
const twoTaskSpec = "# F11 — Data\n\nThe dataset lives in S3.\n\n" +
	"### F11.1.T1 — Load the dataset\n\nRead it in batches:\n\n```go\nfunc Load(batch int) error\n```\n\n- **Model**: claude/opus\n\n" +
	"### F11.1.T2 — Draw the chart\n\nOne bar per month.\n"

const loadSection = "### F11.1.T1 — Load the dataset\n\nRead it in batches:\n\n```go\nfunc Load(batch int) error\n```\n\n- **Model**: claude/opus\n"

// loadTask is the first task as `orch atomize` makes it.
func loadTask(specRef string) model.Task {
	tk := specTask(specRef)
	tk.Description = "Read it in batches:"
	return tk
}

// smallRoute is a copy of r that takes small tasks only.
func smallRoute(r model.RouteEntry) model.RouteEntry {
	size := model.TaskSizeSmall
	r.TaskSize = &size
	return r
}

// promptOf is the prompt taskID's last attempt was given.
func (f *reapFixture) promptOf(t *testing.T, taskID string) string {
	t.Helper()
	body, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, taskID+".txt")) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	return string(body)
}

// todaysPrompt is tk's prompt on a route with no task_size, whose bytes the
// goldens of internal/prompt pin.
func todaysPrompt(tk model.Task, workdir string, state prompt.SpecState) string {
	body, _ := prompt.Render(tk, nil, tk.SpecRef, prompt.Options{ProjectRoot: workdir, Spec: state})
	return body
}

// A small route's agent is given its section of the spec, read where it runs;
// the same task on a normal route gets today's prompt.
func TestSmallRoutePromptCarriesTheTasksSection(t *testing.T) {
	for _, small := range []bool{true, false} {
		name := "a normal route"
		if small {
			name = "a small route"
		}
		t.Run(name, func(t *testing.T) {
			tk := loadTask("f11.md#F11.1.T1")
			f := newReapFixture(t, []model.Task{tk}, map[string]fakeResponse{tk.ID: okResponse()},
				SchedulerOptions{WorktreeMode: true, BaseBranch: "main"})
			if small {
				f.s.Routes["claude/opus"] = smallRoute(f.s.Routes["claude/opus"])
			}
			wt := &specWorktree{recordingWorktree: recordingWorktree{dir: t.TempDir()}, spec: twoTaskSpec}
			f.s.Worktree = wt
			// The project's copy is another version; the agent runs in the worktree.
			write(t, filepath.Join(f.s.Opts.Cwd, "specs", "f11.md"), "### F11.1.T1 — Load\n\nThe project's own copy.\n")

			f.runOnce(t)

			body := f.promptOf(t, tk.ID)
			today := todaysPrompt(tk, promptWorkdir(t, body), prompt.SpecUnchecked)
			if !small {
				if body != today {
					t.Errorf("the prompt of a normal route changed:\n%s\nwant\n%s", body, today)
				}
				return
			}
			if !strings.Contains(body, "\n<description>\n"+loadSection+"</description>\n") {
				t.Errorf("the description block is not the task's section:\n%s", body)
			}
			for _, other := range []string{"F11.1.T2", "Draw the chart", "One bar per month", "lives in S3", "The project's own copy"} {
				if strings.Contains(body, other) {
					t.Errorf("the prompt has %q, which is not in the task's section", other)
				}
			}
			if !strings.Contains(body, "\nSpec ref: specs/f11.md#F11.1.T1 (its section is the description above, whole: do not open the file)\n") {
				t.Errorf("the agent is not told that its section is there:\n%s", body)
			}
		})
	}
}

// promptWorkdir is the directory a prompt tells its agent it runs in.
func promptWorkdir(t *testing.T, body string) string {
	t.Helper()
	_, rest, ok := strings.Cut(body, "\nWorking dir: ")
	dir, _, _ := strings.Cut(rest, "\n")
	if !ok || dir == "" {
		t.Fatalf("no working dir in:\n%s", body)
	}
	return dir
}

// With no section of its own to carry, a small task gets today's prompt: above
// all, a ref without an anchor must not bring the whole file in.
func TestSmallRouteWithoutASectionKeepsTodaysPrompt(t *testing.T) {
	tests := []struct {
		name  string
		ref   string
		spec  func(t *testing.T, path string)
		state prompt.SpecState
		log   string
	}{
		{name: "a ref without an anchor", ref: "f11.md"},
		{name: "a ref with an empty anchor", ref: "f11.md# "},
		{name: "no spec ref"},
		// The file is there and has the heading, but it is not the project's.
		{name: "a ref that leaves the project", ref: "../../out.md#F11.1.T1",
			spec: func(t *testing.T, path string) {
				t.Helper()
				out := filepath.Join(filepath.Dir(path), "..", "..", "out.md")
				if err := os.WriteFile(out, []byte("### F11.1.T1 — Outside\n\nnot the project's\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
		{name: "no such heading", ref: "f11.md#F11.1.T9", state: prompt.SpecAnchorMissing},
		{name: "no such file", ref: "f12.md#F11.1.T1", state: prompt.SpecFileMissing},
		{name: "a spec that cannot be read", ref: "f11.md#F11.1.T1", log: "reading the task's section of the spec failed",
			spec: func(t *testing.T, path string) {
				t.Helper()
				if err := os.MkdirAll(path, 0o750); err != nil {
					t.Fatal(err)
				}
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tk := loadTask(tt.ref)
			f := newReapFixture(t, []model.Task{tk}, map[string]fakeResponse{tk.ID: okResponse()}, SchedulerOptions{})
			f.s.Routes["claude/opus"] = smallRoute(f.s.Routes["claude/opus"])
			var logs bytes.Buffer
			f.s.Log = slog.New(slog.NewTextHandler(&logs, nil))
			path := filepath.Join(f.s.Opts.Cwd, "specs", "f11.md")
			if tt.spec != nil {
				tt.spec(t, path)
			} else {
				write(t, path, twoTaskSpec)
			}

			f.runOnce(t)

			if got, want := f.promptOf(t, tk.ID), todaysPrompt(tk, f.s.Opts.Cwd, tt.state); got != want {
				t.Errorf("the prompt changed:\n%s\nwant\n%s", got, want)
			}
			if !strings.Contains(logs.String(), tt.log) {
				t.Errorf("the log does not say %q:\n%s", tt.log, logs.String())
			}
		})
	}
}

// The size of an attempt is that of the route that runs it (F28, D3): after a
// failover from a small route to a normal one, the second prompt is the one the
// task gets when no route is small; the other way round, it carries the section.
func TestFailoverPromptFollowsTheRouteItLandsOn(t *testing.T) {
	cwd := t.TempDir() // one for every run: the prompt names it
	write(t, filepath.Join(cwd, "specs", "f11.md"), twoTaskSpec)
	normal, small := func(r model.RouteEntry) model.RouteEntry { return r }, smallRoute
	prompts := func(claude, codex func(model.RouteEntry) model.RouteEntry) (first, second string) {
		tk := loadTask("f11.md#F11.1.T1")
		f := newReapFixture(t, []model.Task{tk}, map[string]fakeResponse{tk.ID: failResponse("429 rate limit exceeded")},
			SchedulerOptions{PerProvider: map[string]int{"claude": 4, "codex": 4}})
		f.s.Opts.Cwd = cwd
		fake, _ := FakeProviderDir()
		write(t, filepath.Join(fake, "codex", "_default.out"), codexOK)
		opus := route(model.BackendClaude, "opus", false)
		opus.Failover = []string{"codex/gpt"}
		f.s.Routes = map[string]model.RouteEntry{
			"claude/opus": claude(opus),
			"codex/gpt":   codex(route(model.BackendCodex, "gpt-5.5", false)),
		}
		for i, want := range []string{tk.ID + "@claude", tk.ID + "@codex"} {
			if got := f.dispatchedOn(t); !equalStrings(got, []string{want}) {
				t.Fatalf("attempt %d dispatched %v, want %s", i+1, got, want)
			}
			first, second = second, f.promptOf(t, tk.ID)
		}
		return first, second
	}

	todaysFirst, todaysSecond := prompts(normal, normal)
	first, second := prompts(small, normal)
	if !strings.Contains(first, loadSection) {
		t.Errorf("the small route's prompt has no section:\n%s", first)
	}
	if second != todaysSecond {
		t.Errorf("after the failover to a normal route the prompt is\n%s\nwant today's\n%s", second, todaysSecond)
	}

	first, second = prompts(normal, small)
	if first != todaysFirst {
		t.Errorf("the normal route's prompt is\n%s\nwant today's\n%s", first, todaysFirst)
	}
	if !strings.Contains(second, loadSection) {
		t.Errorf("after the failover to a small route the prompt has no section:\n%s", second)
	}
}
