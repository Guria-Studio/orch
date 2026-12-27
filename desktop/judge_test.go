package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/judge"
)

const judgeSecret = "sk-judge-very-secret-123"

const judgeSuggests = "verify:\n  enabled: true\n  judge:\n    destination: openrouter\n"

func judgeEnv(t *testing.T, cfg string) (*Judge, string) {
	t.Helper()
	p, root, _ := personalEnv(t, cfg)
	// Under go test the judge's files are only where this says.
	t.Setenv(judge.TestDirEnv, filepath.Join(os.Getenv("HOME"), ".orch"))
	return &Judge{projects: p.projects}, root
}

func judgeRead(t *testing.T, s *Judge, root string) JudgeState {
	t.Helper()
	st, err := s.Read(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func shownFor(st JudgeState) JudgeShown {
	shown := JudgeShown{Folder: st.Folder, Origin: st.Origin, Destination: st.Destination, Model: st.Model}
	for _, d := range st.Destinations {
		if d.ID == st.Destination {
			shown.Address = d.Address
		}
	}
	return shown
}

func judgeFiles(t *testing.T) []string {
	t.Helper()
	personal, err := judge.Path()
	if err != nil {
		t.Fatal(err)
	}
	approved, err := approvals.Path()
	if err != nil {
		t.Fatal(err)
	}
	return []string{personal, approved}
}

// noKeyIn fails when v, as the window would get it, holds the key.
func noKeyIn(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), judgeSecret) {
		t.Fatalf("the key is in %s", b)
	}
}

func approvedJudge(t *testing.T) (*Judge, string) {
	t.Helper()
	s, root := judgeEnv(t, judgeSuggests)
	ctx := context.Background()
	st, err := s.SetKey(ctx, root, judge.OpenRouter, judgeSecret, shownAt(judge.OpenRouter))
	if err != nil {
		t.Fatal(err)
	}
	noKeyIn(t, st)
	got, err := s.Approve(ctx, root, shownFor(st))
	if err != nil || got.Changed || !got.State.On || !got.State.Approved {
		t.Fatalf("approve = %+v, %v", got, err)
	}
	noKeyIn(t, got)
	return s, root
}

func TestAJudgeSuggestionIsOffAndReadingWritesNothing(t *testing.T) {
	s, root := judgeEnv(t, judgeSuggests)
	st := judgeRead(t, s, root)
	if st.Destination != judge.OpenRouter || st.Model != judge.DefaultModel(judge.OpenRouter) || st.On || !st.Suggested || st.Approved {
		t.Fatalf("state = %+v", st)
	}
	for _, path := range judgeFiles(t) {
		if fileThere(path) {
			t.Fatalf("reading wrote %s", path)
		}
	}
}

func TestOffKeepsTheChoiceKeyAndApproval(t *testing.T) {
	s, root := approvedJudge(t)
	ctx := context.Background()
	st, err := s.SetOn(ctx, root, false)
	if err != nil || st.On || !st.Approved || !st.Keys[judge.OpenRouter] || st.Destination != judge.OpenRouter || st.Suggested {
		t.Fatalf("off = %+v, %v", st, err)
	}
	if st, err = s.SetOn(ctx, root, true); err != nil || !st.On {
		t.Fatalf("on again = %+v, %v", st, err)
	}
}

func TestTheEngineSeesTheWindowsApprovalUntilRevoked(t *testing.T) {
	s, root := approvedJudge(t)
	ctx := context.Background()
	now, err := judge.Resolve(ctx, root, judge.OpenRouter, "")
	if err != nil || !now.Approved || !now.Choice.On {
		t.Fatalf("engine sees %+v, %v", now.Choice, err)
	}
	st, err := s.Revoke(ctx, root)
	if err != nil || st.Approved || !st.Keys[judge.OpenRouter] {
		t.Fatalf("revoked = %+v, %v", st, err)
	}
}

func TestAnotherModelIsOffUntilApproved(t *testing.T) {
	s, root := approvedJudge(t)
	ctx := context.Background()
	st, err := s.Choose(ctx, root, judge.OpenRouter, "acme/other")
	if err != nil || st.On || st.Approved || st.Model != "acme/other" {
		t.Fatalf("chosen = %+v, %v", st, err)
	}
	if st, err = s.SetOn(ctx, root, true); err == nil || st.On {
		t.Fatalf("turned on unapproved: %+v", st)
	}
}

func TestJudgeApproveAcceptsOnlyWhatWasShown(t *testing.T) {
	for name, change := range map[string]func(*JudgeShown){
		"folder":      func(s *JudgeShown) { s.Folder += "x" },
		"origin":      func(s *JudgeShown) { s.Origin = "git@host:other" },
		"destination": func(s *JudgeShown) { s.Destination = judge.TypeSafe },
		"model":       func(s *JudgeShown) { s.Model = "acme/other" },
		"address":     func(s *JudgeShown) { s.Address = "https://elsewhere.example" },
	} {
		t.Run(name, func(t *testing.T) {
			s, root := judgeEnv(t, judgeSuggests)
			shown := shownFor(judgeRead(t, s, root))
			change(&shown)
			got, err := s.Approve(context.Background(), root, shown)
			if err != nil || !got.Changed || got.State.On {
				t.Fatalf("answer = %+v, %v", got, err)
			}
			if path := judgeFiles(t)[1]; fileThere(path) {
				t.Fatal("an approval was written")
			}
		})
	}
}

func TestJudgeNeedsItsKey(t *testing.T) {
	s, root := judgeEnv(t, judgeSuggests)
	got, err := s.Approve(context.Background(), root, shownFor(judgeRead(t, s, root)))
	if err == nil || got.State.On {
		t.Fatalf("approved with no key: %+v", got)
	}
}

func TestAnotherAddressDropsTheKeyAndTheApproval(t *testing.T) {
	s, root := judgeEnv(t, "")
	ctx := context.Background()
	if _, err := s.Choose(ctx, root, judge.NineRouter, "oc/jev-1.13-free"); err != nil {
		t.Fatal(err)
	}
	st, err := s.SetKey(ctx, root, judge.NineRouter, judgeSecret, shownAt(judge.NineRouter))
	if err != nil {
		t.Fatal(err)
	}
	if got, err := s.Approve(ctx, root, shownFor(st)); err != nil || !got.State.On {
		t.Fatalf("approve = %+v, %v", got, err)
	}
	st, err = s.SetAddress(ctx, root, judge.NineRouter, "http://127.0.0.1:1")
	if err != nil || st.Approved || st.Keys[judge.NineRouter] {
		t.Fatalf("after another address = %+v, %v", st, err)
	}
}

func TestJudgeRefusesAServerFolderAndATasksAgent(t *testing.T) {
	writes := func(s *Judge, root string) []error {
		ctx := context.Background()
		_, a := s.Choose(ctx, root, judge.OpenRouter, "m")
		_, b := s.SetOn(ctx, root, false)
		_, c := s.Approve(ctx, root, JudgeShown{})
		_, d := s.SetKey(ctx, root, judge.OpenRouter, judgeSecret, shownAt(judge.OpenRouter))
		_, e := s.RemoveKey(ctx, root, judge.OpenRouter)
		_, f := s.SetAddress(ctx, root, judge.Own, "http://127.0.0.1:1")
		_, g := s.Test(ctx, root, judge.OpenRouter, "m", shownAt(judge.OpenRouter))
		_, h := s.Revoke(ctx, root)
		return []error{a, b, c, d, e, f, g, h}
	}
	refused := func(t *testing.T, errs []error) {
		t.Helper()
		for i, err := range errs {
			if err == nil || strings.Contains(err.Error(), judgeSecret) {
				t.Fatalf("write %d = %v", i, err)
			}
		}
		for _, path := range judgeFiles(t) {
			if fileThere(path) {
				t.Fatalf("%s was written", path)
			}
		}
	}
	t.Run("server", func(t *testing.T) {
		s, _ := judgeEnv(t, "")
		refused(t, writes(s, "remote://ab12cd34/srv/app"))
	})
	t.Run("task", func(t *testing.T) {
		s, root := judgeEnv(t, "")
		t.Setenv("ORCH_TASK_ID", "T1")
		refused(t, writes(s, root))
		if _, set := os.LookupEnv("ORCH_TASK_ID"); !set {
			t.Fatal("not a task")
		}
	})
}

func TestJudgeServerCommandsQuoteThePath(t *testing.T) {
	s, _ := judgeEnv(t, "")
	root := "remote://ab12cd34/srv/it's here"
	if st := judgeRead(t, s, root); !st.Server || st.Supported || st.Folder != "/srv/it's here" || len(st.Destinations) == 0 || len(st.Keys) != 0 {
		t.Fatalf("state = %+v", st)
	}
	got, err := s.Commands(root, judge.NineRouter, "oc/jev-1.13-free", "http://127.0.0.1:20128")
	if err != nil {
		t.Fatal(err)
	}
	project := ` --project-root '/srv/it'\''s here'`
	want := []string{
		"orch judge use 9router --model 'oc/jev-1.13-free' --address 'http://127.0.0.1:20128'" + project,
		"orch judge key 9router",
		"orch approve judge" + project,
		"orch judge on" + project,
		"orch judge off" + project,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("commands = %q", got)
	}
	got, err = s.Commands(root, judge.OpenRouter, "$(rm -rf /)", "http://127.0.0.1:1")
	if err != nil || got[0] != "orch judge use openrouter"+project {
		t.Fatalf("commands = %q, %v", got, err)
	}
	if got, _ := s.Commands("remote://ab12cd34/srv/a\nb", judge.OpenRouter, "m", ""); len(got) != 0 {
		t.Fatalf("commands for a hidden character = %q", got)
	}
}

func TestJudgeTestAsksTheExampleWithoutTheKeyInTheAnswer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"answers":{"met":{"type":"noul","noul":0.97},"tests":{"type":"noul","noul":0.03}}}`))
	}))
	t.Cleanup(server.Close)
	t.Cleanup(judge.AllowTestServer(server.URL))
	s, root := judgeEnv(t, "")
	ctx := context.Background()
	if _, err := s.SetAddress(ctx, root, judge.Own, server.URL); err != nil {
		t.Fatal(err)
	}
	got, err := s.Test(ctx, root, judge.Own, "kev-latest", judgeRead(t, s, root).Destinations[2].Address)
	if err != nil || got.Failure != "" || len(got.Answers) != 2 || got.Answers[0].P != 0.97 {
		t.Fatalf("test = %+v, %v", got, err)
	}
}

// shownAt is the address a window shows for destination with nothing saved.
func shownAt(destination string) string {
	info, _ := judge.Info(destination)
	return info.Address
}
