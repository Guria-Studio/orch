package engine

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	bundle "github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/state"
)

func opinion() *contract.JudgeOpinion {
	return &contract.JudgeOpinion{Provider: "openrouter", Model: "typesafe/jev-1.16", InputTokens: 1200, CostUSD: 0.00005, CostReported: true, DurationS: 0.4,
		Answers: []contract.JudgeAnswer{{ID: "c1", Kind: "criterion", Text: "loads", P: 0.1, Answer: "no"}}}
}

func opinionSpend(b *fakeBackend) []state.Spend {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []state.Spend
	for _, s := range b.spend {
		if s.Backend == "judge" {
			out = append(out, s)
		}
	}
	return out
}

func TestTheOpinionIsRecorded(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}, opinion: opinion()}
	f, _ := verifyFixture(t, v, 2)
	f.runOnce(t)

	extra := f.backend.eventExtra("C-1", EventVerifyPassed)
	if got, _ := extra["judge"].(*contract.JudgeOpinion); got == nil || got.Answers[0].Answer != "no" {
		t.Errorf("verify_passed = %v", extra)
	}
	rows := opinionSpend(f.backend)
	if len(rows) != 1 || rows[0].TaskID != state.JudgeSpendID("C-1", 1) || rows[0].CostUSD != 0.00005 || rows[0].TokensIn != 1200 || rows[0].Model != "typesafe/jev-1.16" {
		t.Errorf("spend = %+v", rows)
	}
	path, _ := extra["evidence"].(string)
	raw, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, filepath.FromSlash(path))) // #nosec G304 -- a temp dir this test made
	if err != nil {
		t.Fatal(err)
	}
	var m bundle.Manifest
	if err := json.Unmarshal(raw, &m); err != nil || m.Judge == nil || m.Judge.Model != "typesafe/jev-1.16" {
		t.Errorf("evidence judge = %+v, %v", m.Judge, err)
	}
}

// No answer changes nothing about the task, and nothing was spent.
func TestAnUnavailableOpinionChangesNothing(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}, opinion: &contract.JudgeOpinion{Provider: "own", Model: "m", Unavailable: "timed out"}}
	f, _ := verifyFixture(t, v, 2)
	f.runOnce(t)

	events := f.backend.eventTypes("C-1")
	if slices.Contains(events, EventVerifyFailed) || !slices.Contains(events, EventVerifyPassed) || len(v.reqs) != 1 {
		t.Errorf("events = %v, %d verifies", events, len(v.reqs))
	}
	if rows := opinionSpend(f.backend); len(rows) != 0 {
		t.Errorf("spend = %+v", rows)
	}
	if got, _ := f.backend.eventExtra("C-1", EventVerifyPassed)["judge"].(*contract.JudgeOpinion); got == nil || got.Unavailable != "timed out" {
		t.Errorf("the opinion is not recorded: %+v", got)
	}
}

func TestWithTheJudgeOffNothingOfItIsWritten(t *testing.T) {
	f, _ := verifyFixture(t, &scriptedVerifier{answers: []string{""}}, 2)
	f.runOnce(t)
	if _, ok := f.backend.eventExtra("C-1", EventVerifyPassed)["judge"]; ok || len(opinionSpend(f.backend)) != 0 {
		t.Error("the judge is off and something of it was written")
	}
}

func TestAReverifyKeepsTheOpinion(t *testing.T) {
	cmd := &cmdVerifier{cmd: "test -f feature.txt", opinion: opinion()}
	var moveBase func()
	cmd.before = func(call int) {
		if call == 1 {
			moveBase()
		}
	}
	f, _, mb := landFixture(t, cmd, false)
	moveBase = mb
	f.runOnce(t)
	if len(cmd.requests()) != 2 {
		t.Fatalf("verified %d times", len(cmd.requests()))
	}
	if got, _ := f.backend.eventExtra("C-1", EventVerifyPassed)["judge"].(*contract.JudgeOpinion); got == nil || len(got.Answers) != 1 {
		t.Errorf("the re-verify lost the opinion: %+v", got)
	}
	if rows := opinionSpend(f.backend); len(rows) != 1 {
		t.Errorf("spend = %+v", rows)
	}
}

// The run builds the judge from the person's choice, read at each verify.
func TestJudgeSetupIsThePersonsChoice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	root := t.TempDir()
	key, err := approvals.ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	store, _ := judge.Path()
	approved, _ := approvals.Path()
	cfg := config.Judge{Destination: "openrouter", Model: "typesafe/jev-1.16", TimeoutS: 20, MaxRequests: 4}
	setup := judgeSetup(root, cfg, nil, io.Discard)
	ctx := context.Background()
	// The project's suggestion turns nothing on.
	if got := setup(ctx); got != nil {
		t.Fatalf("on by the project's file alone: %+v", got.Destination)
	}
	if err := judge.SetKey(store, "openrouter", "FAKE-judge-key-0000"); err != nil {
		t.Fatal(err)
	}
	choice := judge.Choice{On: true, Destination: "openrouter", Model: "perplexity/pplx-decider-v1.3:free"}
	if err := judge.SetChoice(store, key, choice); err != nil {
		t.Fatal(err)
	}
	got := setup(ctx)
	if got == nil || got.Approved || got.Model != choice.Model || got.Tokens != 200_000 || got.MaxRequests != 4 || got.Timeout != 20*time.Second || got.Refuse != "" {
		t.Fatalf("chosen, not approved: %+v", got != nil)
	}
	if err := approvals.ApproveJudge(approved, key, "openrouter", approvals.Judge{Model: choice.Model, URL: got.Access.URL}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := setup(ctx); got == nil || !got.Approved {
		t.Fatal("not approved after approving")
	}
	gate := budget.NewGate(&spentAll{}, &budget.Config{Providers: map[string]budget.ProviderBudget{"judge": {WindowHours: 5, TokenBudget: 10, ThresholdPct: 50}}})
	setup = judgeSetup(root, cfg, gate, io.Discard)
	if got := setup(ctx); got == nil || got.Refuse != judge.OverQuota {
		t.Error("over its budget and still asked")
	}
	choice.On = false
	if err := judge.SetChoice(store, key, choice); err != nil {
		t.Fatal(err)
	}
	if got := setup(ctx); got != nil {
		t.Error("turned off and still on")
	}
}

// A repository's config cannot raise what one attempt may send or wait.
func TestAProjectCannotRaiseTheJudgesLimits(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	root := t.TempDir()
	if err := judge.Use(context.Background(), root, "openrouter", "typesafe/jev-1.16", ""); err != nil {
		t.Fatal(err)
	}
	if err := judge.SetOn(context.Background(), root, true, "", ""); err != nil {
		t.Fatal(err)
	}
	raised := config.Judge{ContextTokens: 250_000, TimeoutS: 120, MaxRequests: 16}
	got := judgeSetup(root, raised, nil, io.Discard)(context.Background())
	if got == nil || got.Tokens != 30_000 || got.Timeout != 20*time.Second || got.MaxRequests != 4 {
		t.Fatalf("%d tokens, %v, %d requests", got.Tokens, got.Timeout, got.MaxRequests)
	}
}

type spentAll struct{}

func (*spentAll) SpendSince(context.Context, string, time.Time) ([]state.Spend, error) {
	return []state.Spend{{TS: time.Now().UTC().Format(time.RFC3339), Backend: "judge", TokensIn: 1000}}, nil
}

// Lowering keeps the ceiling it was lowered from, so it never sends more.
func TestALoweredLimitKeepsItsCeiling(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	root := t.TempDir()
	if err := judge.Use(context.Background(), root, "openrouter", "typesafe/jev-1.16", ""); err != nil {
		t.Fatal(err)
	}
	got := judgeSetup(root, config.Judge{ContextTokens: 20_000, TimeoutS: 20, MaxRequests: 2}, nil, io.Discard)(context.Background())
	if got == nil || got.Tokens != 20_000 || got.MaxRequests != 2 || got.CeilTokens != 30_000 || got.CeilRequests != 4 {
		t.Fatalf("%+v", got != nil)
	}
}
