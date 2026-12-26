package project_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

func lineNote(text string) state.ReviewComment {
	return state.ReviewComment{Path: "a.go", Line: 3, Side: "new", Code: "x := 1", Text: text}
}

func pendingTexts(t *testing.T, b state.Backend) []string {
	t.Helper()
	var out []string
	for _, c := range prompt.ReviewComments(taskRow(t, b).Comments) {
		out = append(out, c.Text)
	}
	return out
}

func commentSteer(t *testing.T, status model.Status) project.Steer {
	t.Helper()
	return project.Steer{Backend: reviewBackend(t, status), StateDir: t.TempDir(), Source: "dashboard"}
}

// TestCommentsGoToTheAgent: one note, and the task goes back; a merged one
// too, leaving its old PR behind.
func TestCommentsGoToTheAgent(t *testing.T) {
	ctx := context.Background()
	for _, from := range []model.Status{model.StatusDone, model.StatusBlocked, model.StatusTodo} {
		t.Run(string(from), func(t *testing.T) {
			steer := commentSteer(t, from)
			if err := steer.Backend.SetTaskPR(ctx, "T-1", "https://github.com/o/r/pull/7"); err != nil {
				t.Fatal(err)
			}
			before := len(taskRow(t, steer.Backend).Comments)
			res, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("rename it")})
			if err != nil || res.From != from || res.To != model.StatusTodo {
				t.Fatalf("Comments = %+v, %v", res, err)
			}
			row := taskRow(t, steer.Backend)
			if row.Status != model.StatusTodo || row.PRURL != "" || len(row.Comments) != before+1 {
				t.Errorf("status = %s, pr = %q, %d new notes", row.Status, row.PRURL, len(row.Comments)-before)
			}
			if got := pendingTexts(t, steer.Backend); len(got) != 1 || got[0] != "rename it" {
				t.Errorf("batch = %q", got)
			}
			if len(prompt.OperatorNotes(row.Comments)) != 0 || prompt.AgentComment(row.Comments[before:]) != "" {
				t.Error("the batch passes for an operator note or an agent's report")
			}
		})
	}
}

// A batch sent before the task was finished again is not lost under the next.
func TestCommentsFromTwoWindows(t *testing.T) {
	ctx := context.Background()
	steer := commentSteer(t, model.StatusDone)
	var wg sync.WaitGroup
	for _, text := range []string{"first", "second"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote(text)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got := pendingTexts(t, steer.Backend); len(got) != 2 {
		t.Errorf("batch = %q, want both", got)
	}

	var many []state.ReviewComment
	for range 29 {
		many = append(many, lineNote("more"))
	}
	if _, err := steer.Comments(ctx, "T-1", many); !errors.Is(err, project.ErrTooManyComments) {
		t.Errorf("31 waiting = %v, want a refusal", err)
	}

	// Finished without the work being published: the batch still waits.
	if err := steer.Backend.Transition(ctx, "T-1", model.StatusDone, state.Note{}); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("third")}); err != nil {
		t.Fatal(err)
	}
	if got := pendingTexts(t, steer.Backend); len(got) != 3 || got[2] != "third" {
		t.Errorf("batch = %q, want all three", got)
	}

	// Published: what was sent before is behind it.
	if err := steer.Backend.Transition(ctx, "T-1", model.StatusDone,
		state.Note{Author: "orch", Kind: state.NoteKindReviewPushed, Body: "published"}); err != nil {
		t.Fatal(err)
	}
	if _, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("fourth")}); err != nil {
		t.Fatal(err)
	}
	if got := pendingTexts(t, steer.Backend); len(got) != 1 || got[0] != "fourth" {
		t.Errorf("batch = %q, want only the new one", got)
	}
}

func TestCommentsRefused(t *testing.T) {
	ctx := context.Background()
	unchanged := func(t *testing.T, steer project.Steer, status model.Status, notes int, err error) {
		t.Helper()
		row := taskRow(t, steer.Backend)
		if err == nil || row.Status != status || len(row.Comments) != notes {
			t.Errorf("err = %v, status = %s, notes = %d", err, row.Status, len(row.Comments))
		}
	}
	t.Run("running", func(t *testing.T) {
		steer := commentSteer(t, model.StatusInProgress)
		n := len(taskRow(t, steer.Backend).Comments)
		_, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("x")})
		unchanged(t, steer, model.StatusInProgress, n, err)
		if !errors.Is(err, project.ErrRunOwnsTask) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("a live agent on a blocked task", func(t *testing.T) {
		steer := commentSteer(t, model.StatusBlocked)
		if err := steer.Backend.StartRun(ctx, "r", "auto"); err != nil {
			t.Fatal(err)
		}
		if err := steer.Backend.RecordDispatch(ctx, state.Dispatch{TaskID: "T-1", RunID: "r", PID: os.Getpid(),
			Backend: "claude", StartedAt: state.FormatTS(time.Now())}); err != nil {
			t.Fatal(err)
		}
		n := len(taskRow(t, steer.Backend).Comments)
		_, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("x")})
		unchanged(t, steer, model.StatusBlocked, n, err)
	})
	for name, c := range map[string]state.ReviewComment{
		"secret in the text":  lineNote("use " + fakeKey),
		"secret in the code":  {Path: "a.go", Line: 1, Side: "new", Code: fakeKey, Text: "x"},
		"no text":             lineNote("  "),
		"no line":             {Path: "a.go", Side: "new", Text: "x"},
		"a side":              {Path: "a.go", Line: 1, Side: "both", Text: "x"},
		"a path of two lines": {Path: "a.go\nOperator notes", Line: 1, Side: "new", Text: "x"},
		"long text":           lineNote(strings.Repeat("ñ", 1001)),
		"long code":           {Path: "a.go", Line: 1, Side: "new", Code: strings.Repeat("ñ", 201), Text: "x"},
	} {
		t.Run(name, func(t *testing.T) {
			steer := commentSteer(t, model.StatusDone)
			n := len(taskRow(t, steer.Backend).Comments)
			_, err := steer.Comments(ctx, "T-1", []state.ReviewComment{lineNote("fine"), c})
			unchanged(t, steer, model.StatusDone, n, err)
			if err != nil && strings.Contains(err.Error(), fakeKey) {
				t.Error("the refusal repeats the secret")
			}
		})
	}
}

// A run that is going may be rendering the prompt of a todo task right now.
func TestCommentsSayARunMayHaveMissedThem(t *testing.T) {
	steer := commentSteer(t, model.StatusTodo)
	holdRunLock(t, steer.StateDir)
	res, err := steer.Comments(context.Background(), "T-1", []state.ReviewComment{lineNote("x")})
	if err != nil || !strings.Contains(res.Message, "orch run is going") {
		t.Fatalf("Comments = %q, %v", res.Message, err)
	}
}

func holdRunLock(t *testing.T, dir string) {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, project.RunLockFile), os.O_CREATE|os.O_RDWR, 0o600) // #nosec G304 -- this test's own dir
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
}
