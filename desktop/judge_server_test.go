package main

import (
	"bytes"
	"context"
	"log"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
)

// A server folder's judge is read and written by the server's part, with the
// key in nothing this Mac keeps, answers or logs.
func TestJudgeSetsUpAServerFolder(t *testing.T) {
	servers, _, id, record := recordedServer(t)
	// The server's part runs in this process: its judge files are beside its
	// record.
	store := filepath.Dir(record)
	if err := os.MkdirAll(store, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(judge.TestDirEnv, store)
	if v, ok := os.LookupEnv("ORCH_TASK_ID"); ok {
		t.Setenv("ORCH_TASK_ID", v)
		if err := os.Unsetenv("ORCH_TASK_ID"); err != nil {
			t.Fatal(err)
		}
	}
	root, err := servers.AddFolder(id, seededDir(t))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	oldSlog, oldLog := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(logs)
	defer func() { slog.SetDefault(oldSlog); log.SetOutput(oldLog) }()

	s := &Judge{projects: servers.projects, servers: servers}
	ctx := context.Background()
	st, err := s.SetKey(ctx, root, judge.OpenRouter, judgeSecret, shownAt(judge.OpenRouter))
	if err != nil || !st.Server || !st.Supported || !st.Keys[judge.OpenRouter] {
		t.Fatalf("SetKey = %+v, %v", st, err)
	}
	noKeyIn(t, st)
	if st, err = s.Choose(ctx, root, judge.OpenRouter, "m"); err != nil || st.Model != "m" {
		t.Fatalf("Choose = %+v, %v", st, err)
	}
	shown := shownFor(st)
	shown.Model = "another"
	got, err := s.Approve(ctx, root, shown)
	if err != nil || !got.Changed || got.State.Approved {
		t.Fatalf("approved what was not there: %+v, %v", got, err)
	}
	got, err = s.Approve(ctx, root, shownFor(st))
	if err != nil || got.Changed || !got.State.Approved || !got.State.Server {
		t.Fatalf("Approve = %+v, %v", got, err)
	}
	noKeyIn(t, got)
	_, err = s.SetAddress(ctx, root, judge.Own, "ftp://x")
	if err == nil || strings.HasPrefix(err.Error(), "remote error") {
		t.Errorf("the server's words: %v", err)
	}
	_, err = s.SetKey(ctx, root, judge.OpenRouter, judgeSecret+" two words", shownAt(judge.OpenRouter))
	if err == nil || strings.Contains(err.Error(), judgeSecret) {
		t.Errorf("a key that is not one: %v", err)
	}
	if strings.Contains(logs.String(), judgeSecret) {
		t.Errorf("the key is in a log:\n%s", logs.String())
	}
}
