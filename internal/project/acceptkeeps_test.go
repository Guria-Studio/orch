package project_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// Accept must not merge what the guard blocked, nor leave work behind a PR.

// fakeKey has a secret's shape without being one.
var fakeKey = "AKIA" + strings.Repeat("Q", 16)

func writeIn(t *testing.T, dir, file, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func eventCount(t *testing.T, b state.Backend, eventType string) int {
	t.Helper()
	events, err := b.Events(context.Background(), "T-1", 50)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range events {
		if e.EventType == eventType {
			n++
		}
	}
	return n
}

// TestAcceptLocallyRunsTheGuard: a blocking finding refuses, committed or
// still pending, and changes nothing.
func TestAcceptLocallyRunsTheGuard(t *testing.T) {
	for _, c := range []struct {
		name, file, body string
		commit, remove   bool
		want             string
	}{
		{"a secret a later commit removed", "key.txt", fakeKey + "\n", true, true, "key.txt"},
		{"a committed env file", ".env", "A=1\n", true, false, ".env"},
		{"a pending secret", "key.txt", fakeKey + "\n", false, false, "key.txt"},
		{"an ignored env file staged by force", ".env", "A=1\n", false, false, ".env"},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			steer, root := localSteer(t, "flag.go")
			wt := worktree.NewManager(root, false).WorktreePath("T-1")
			writeIn(t, wt, c.file, c.body)
			if c.commit {
				gitOut(t, wt, "add", "-A", "-f")
				gitOut(t, wt, "commit", "-q", "-m", "work")
			} else if c.file == ".env" {
				writeIn(t, root, ".git/info/exclude", ".env\n")
				gitOut(t, wt, "add", "-f", ".env")
			}
			if c.remove {
				gitOut(t, wt, "rm", "-q", c.file)
				gitOut(t, wt, "commit", "-q", "-m", "remove it")
			}
			main, branch := gitOut(t, root, "rev-parse", "main"), gitOut(t, root, "rev-parse", "orch/T-1")
			pending := gitOut(t, wt, "status", "--porcelain")
			_, err := steer.Accept(ctx, "T-1")
			if err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "guard") {
				t.Fatalf("Accept = %v, want the guard naming %s", err, c.want)
			}
			if strings.Contains(err.Error(), fakeKey) {
				t.Error("the refusal shows the secret")
			}
			if gitOut(t, root, "rev-parse", "main") != main || gitOut(t, root, "rev-parse", "orch/T-1") != branch {
				t.Error("a refused Accept moved a branch")
			}
			if got := gitOut(t, wt, "status", "--porcelain"); got != pending {
				t.Errorf("worktree status = %q, was %q", got, pending)
			}
			if eventCount(t, steer.Backend, project.EventMergedLocally) != 0 {
				t.Error("a refused Accept recorded a merge")
			}
		})
	}
}

// TestAcceptLocallyWarns: what is set to warn is named and merged.
func TestAcceptLocallyWarns(t *testing.T) {
	steer, root := localSteer(t, "flag.go")
	writeIn(t, worktree.NewManager(root, false).WorktreePath("T-1"), "a.js", "console.log(1)\n")
	msg, err := steer.Accept(context.Background(), "T-1")
	if err != nil || !strings.Contains(msg, "a.js") || !strings.Contains(msg, "warning") {
		t.Fatalf("Accept = %q, %v; want merged, with a warning naming a.js", msg, err)
	}
	gitOut(t, root, "cat-file", "-e", "main:a.js")
}

// forgeSteer is a github-mode project whose T-1 is blocked with an open PR
// and a branch orch/T-1; the fake's head is what the PR holds of it.
func forgeSteer(t *testing.T) (project.Steer, *fakeMerger, string, string) {
	t.Helper()
	steer, root := localSteer(t, "flag.go")
	wt := worktree.NewManager(root, false).WorktreePath("T-1")
	gitOut(t, wt, "add", "-A")
	gitOut(t, wt, "commit", "-q", "-m", "pushed")
	backend := reviewBackend(t, model.StatusBlocked)
	if err := backend.SetTaskPR(context.Background(), "T-1", "https://github.com/o/r/pull/7"); err != nil {
		t.Fatal(err)
	}
	fake := &fakeMerger{head: gitOut(t, root, "rev-parse", "orch/T-1")}
	steer.Backend, steer.Provider, steer.VCS = backend, fake, vcs.Config{Provider: "github"}
	return steer, fake, root, wt
}

func taskRow(t *testing.T, b state.Backend) state.TaskRuntime {
	t.Helper()
	row, err := b.Task(context.Background(), "T-1")
	if err != nil {
		t.Fatal(err)
	}
	return row
}

// TestAcceptWithAForge is the table of what a forge Accept does by what the
// branch, the PR and the forge say.
func TestAcceptWithAForge(t *testing.T) {
	type arrange func(*testing.T, *fakeMerger, string, string)
	unpushed := func(t *testing.T, _ *fakeMerger, _, wt string) {
		for _, f := range []string{"b.go", "c.go"} {
			writeIn(t, wt, f, "x\n")
			gitOut(t, wt, "add", "-A")
			gitOut(t, wt, "commit", "-q", "-m", f)
		}
	}
	for _, c := range []struct {
		name    string
		arrange arrange
		wantErr []string
		merges  int
		status  model.Status
		events  int
	}{
		{name: "in sync", merges: 1, status: model.StatusDone, events: 1},
		{name: "unpushed commits", arrange: unpushed, status: model.StatusBlocked,
			wantErr: []string{"2 commit(s)", "push origin orch/T-1"}},
		{name: "unpushed secret is not told to push", status: model.StatusBlocked,
			arrange: func(t *testing.T, _ *fakeMerger, _, wt string) {
				writeIn(t, wt, "key.txt", fakeKey+"\n")
				gitOut(t, wt, "add", "-A")
				gitOut(t, wt, "commit", "-q", "-m", "key")
			},
			wantErr: []string{"1 commit(s)", "key.txt", "guard"}},
		{name: "offline", status: model.StatusBlocked,
			arrange: func(_ *testing.T, f *fakeMerger, _, _ string) {
				f.headErr = errors.New("error connecting to api.github.com")
			},
			wantErr: []string{"api.github.com", "nothing was merged"}},
		{name: "a head this clone lacks and cannot fetch", status: model.StatusBlocked,
			arrange: func(_ *testing.T, f *fakeMerger, _, _ string) { f.head = strings.Repeat("a", 40) },
			wantErr: []string{"nothing was merged"}},
		{name: "the forge names no head", status: model.StatusBlocked,
			arrange: func(_ *testing.T, f *fakeMerger, _, _ string) { f.head = "" },
			wantErr: []string{"nothing was merged"}},
		{name: "queued", status: model.StatusBlocked, merges: 1,
			arrange: func(_ *testing.T, f *fakeMerger, _, _ string) { f.queued = true }},
		{name: "merged by hand", status: model.StatusDone, events: 1,
			arrange: func(_ *testing.T, f *fakeMerger, _, _ string) { f.state = vcs.PRMerged }},
		{name: "merged by hand, commits left out", status: model.StatusBlocked,
			arrange: func(t *testing.T, f *fakeMerger, root, wt string) {
				unpushed(t, f, root, wt)
				f.state = vcs.PRMerged
			},
			wantErr: []string{"already merged", "2 commit(s)"}},
		{name: "a base merged here and not pushed counts once", status: model.StatusBlocked,
			arrange: func(t *testing.T, _ *fakeMerger, root, wt string) {
				for _, f := range []string{"m1", "m2"} {
					writeIn(t, root, f, "x\n")
					gitOut(t, root, "add", f)
					gitOut(t, root, "commit", "-q", "-m", f)
				}
				gitOut(t, wt, "merge", "-q", "--no-edit", "main")
			},
			wantErr: []string{"1 commit(s)"}},
		{name: "its agent is running", status: model.StatusBlocked, wantErr: []string{"running"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			steer, fake, root, wt := forgeSteer(t)
			if c.arrange != nil {
				c.arrange(t, fake, root, wt)
			}
			if c.name == "its agent is running" {
				if err := steer.Backend.StartRun(ctx, "r", "auto"); err != nil {
					t.Fatal(err)
				}
				if err := steer.Backend.RecordDispatch(ctx, state.Dispatch{TaskID: "T-1", RunID: "r", PID: os.Getpid(), Backend: "claude",
					StartedAt: state.FormatTS(time.Now())}); err != nil {
					t.Fatal(err)
				}
			}
			msg, err := steer.Accept(ctx, "T-1")
			if (err != nil) != (len(c.wantErr) > 0) {
				t.Fatalf("Accept = %q, %v; want an error: %v", msg, err, len(c.wantErr) > 0)
			}
			for _, w := range c.wantErr {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q lacks %q", err, w)
				}
			}
			if err != nil && strings.Contains(err.Error(), fakeKey) {
				t.Error("the refusal shows the secret")
			}
			if len(fake.merged) != c.merges {
				t.Errorf("merges = %v, want %d", fake.merged, c.merges)
			}
			row := taskRow(t, steer.Backend)
			if row.Status != c.status {
				t.Errorf("status = %s, want %s", row.Status, c.status)
			}
			if done := c.status == model.StatusDone; done != (row.CIStatus == "success") {
				t.Errorf("ci_status = %q with status %s", row.CIStatus, row.Status)
			}
			if got := eventCount(t, steer.Backend, project.EventPRMerged); got != c.events {
				t.Errorf("pr_merged events = %d, want %d", got, c.events)
			}
		})
	}
}

// TestAcceptTwiceRecordsOneMerge: the second click, or the run's poller
// having got there first, adds no second event.
func TestAcceptTwiceRecordsOneMerge(t *testing.T) {
	ctx := context.Background()
	steer, fake, _, _ := forgeSteer(t)
	for range 2 {
		if _, err := steer.Accept(ctx, "T-1"); err != nil {
			t.Fatal(err)
		}
	}
	if got := eventCount(t, steer.Backend, project.EventPRMerged); got != 1 || len(fake.merged) != 1 {
		t.Errorf("events %d, merges %v; want one of each", got, fake.merged)
	}
}

// A ref moved onto the task's work hides nothing from Accept: the commit
// recorded at the dispatch is what it is compared with. A person's reset after
// the dispatch is read from the task's comments.
func TestAcceptComparesWithTheRecordedBase(t *testing.T) {
	ctx := context.Background()
	steer, root := localSteer(t, "flag.go")
	base := gitOut(t, root, "rev-parse", "main")
	if err := project.RecordEvent(ctx, steer.Backend, "T-1", "dispatch", map[string]any{"base_commit": base}); err != nil {
		t.Fatal(err)
	}
	wt := worktree.NewManager(root, false).WorktreePath("T-1")
	writeIn(t, wt, "key.txt", fakeKey+"\n")
	gitOut(t, wt, "add", "-A")
	gitOut(t, wt, "commit", "-q", "-m", "work")
	gitOut(t, root, "merge", "-q", "--ff-only", "orch/T-1")
	_, err := steer.Accept(ctx, "T-1")
	if err == nil || !strings.Contains(err.Error(), "key.txt") {
		t.Fatalf("Accept = %v, want the guard naming key.txt", err)
	}

	got, err := project.RecordedCommits(ctx, steer.Backend, "T-1")
	if err != nil || got.Base != base || got.Reset {
		t.Fatalf("recorded = %+v, %v", got, err)
	}
	if err := project.SetStatus(ctx, steer.Backend, "T-1", model.StatusTodo, project.Note{Author: "operator"}); err != nil {
		t.Fatal(err)
	}
	if got, err = project.RecordedCommits(ctx, steer.Backend, "T-1"); err != nil || !got.Reset {
		t.Errorf("after a person's move to todo: %+v, %v", got, err)
	}
}
