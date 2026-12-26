package scaffold

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

// What `opencode models` listed on a machine with only the opencode-go
// provider configured: two of the packaged routes' models, and one no route
// runs.
var opencodeListed = ModelLists{model.BackendOpencode: {"opencode-go/kimi-k3", "opencode-go/glm-5.2", "opencode-go/hy3"}}

func onlyInstalled(bs ...model.Backend) func(model.Backend) bool {
	return func(b model.Backend) bool { return slices.Contains(bs, b) }
}

// #397: a CLI that listed its models keeps only the packaged routes it runs;
// every other backend keeps all of its routes.
func TestModelListsAvailableDropsUnlistedRoutes(t *testing.T) {
	packaged, err := PackagedRouter()
	if err != nil {
		t.Fatal(err)
	}
	kept, dropped := opencodeListed.Available(packaged)
	for _, k := range []string{"opencode/kimi-k3", "opencode-go/kimi-k3", "opencode/glm-5.2", "claude/opus", "agy/pro"} {
		if _, ok := kept[k]; !ok {
			t.Errorf("%s dropped; its model is listed, or its CLI listed nothing", k)
		}
	}
	for _, k := range []string{"opencode/deepseek-v4-pro", "opencode/gemini-2.5-pro", "opencode-go/glm-5.1"} {
		if _, ok := kept[k]; ok {
			t.Errorf("%s kept; opencode does not list its model", k)
		}
		if !slices.Contains(dropped, k) {
			t.Errorf("%s not reported as dropped: %q", k, dropped)
		}
	}
	if !slices.IsSorted(dropped) {
		t.Errorf("dropped not sorted: %q", dropped)
	}
	if len(kept)+len(dropped) != len(packaged) {
		t.Errorf("%d kept + %d dropped != %d packaged", len(kept), len(dropped), len(packaged))
	}
	// No lists at all is today's behaviour: everything kept.
	if all, none := ModelLists(nil).Available(packaged); len(all) != len(packaged) || len(none) != 0 {
		t.Errorf("nil lists: kept %d of %d, dropped %q", len(all), len(packaged), none)
	}
}

func TestModelListsUnrouted(t *testing.T) {
	packaged, err := PackagedRouter()
	if err != nil {
		t.Fatal(err)
	}
	got := opencodeListed.Unrouted(packaged)
	if want := []string{"opencode-go/hy3"}; !slices.Equal(got[model.BackendOpencode], want) {
		t.Errorf("unrouted = %q, want %q", got[model.BackendOpencode], want)
	}
}

// Acceptance: with opencode installed, the tier defaults are models opencode
// lists. Without the list, premium was opencode/deepseek-v4-pro, whose
// deepseek/ provider this machine has not configured.
func TestInstalledTierDefaultsUseListedModels(t *testing.T) {
	got, err := InstalledTierDefaults(onlyInstalled(model.BackendOpencode), opencodeListed)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"premium": "opencode/kimi-k3", "standard": "opencode/glm-5.2", "cheap": "opencode-go/kimi-k3"}
	for tier, k := range want {
		if got[tier] != k {
			t.Errorf("%s = %q, want %q (all: %v)", tier, got[tier], k, got)
		}
	}
}

func TestSeedInstalledRoutesSkipsUnlisted(t *testing.T) {
	root := t.TempDir()
	if _, err := Run(Options{Root: root, NoSampleTask: true}); err != nil {
		t.Fatal(err)
	}
	keys, err := SeedInstalledRoutes(root, onlyInstalled(model.BackendOpencode), opencodeListed)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(keys)
	if want := []string{"opencode-go/kimi-k3", "opencode/glm-5.2", "opencode/kimi-k3"}; !slices.Equal(keys, want) {
		t.Errorf("seeded %q, want %q", keys, want)
	}
	rtr, err := router.Load(filepath.Join(root, ".orchestrator", "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := rtr["opencode/deepseek-v4-pro"]; ok {
		t.Error("seeded a route opencode does not list")
	}
}

// fakeCLIs puts shell scripts named after CLIs on PATH, and nothing else.
func fakeCLIs(t *testing.T, scripts map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a test's fake CLI must be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

// Never block init: a CLI that hangs is cut off at the timeout, one that fails
// or prints nothing readable is reported, and neither stops the others.
func TestDiscoverModelsFallsBackOnFailure(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	fakeCLIs(t, map[string]string{
		"opencode": `printf 'opencode-go/kimi-k3\nopencode-go/hy3\n'`,
		"agy":      `exec /bin/sleep 120`,
		"codex":    `echo 'not logged in'; exit 1`,
		"claude":   `exit 0`,
	})
	prev := discoverTimeout
	// Only the hung CLI is on the short timeout: 300ms is less than a script
	// written a moment ago can take to start on a Mac (#826).
	discoverTimeout = func(b model.Backend) time.Duration {
		if b == model.BackendAgy {
			return 300 * time.Millisecond
		}
		return time.Minute
	}
	t.Cleanup(func() { discoverTimeout = prev })

	start := time.Now()
	lists, failed := DiscoverModels(context.Background(), router.OnPath)
	if d := time.Since(start); d > time.Minute {
		t.Fatalf("discovery took %v; a hung CLI must not hold init", d)
	}
	if want := []string{"opencode-go/kimi-k3", "opencode-go/hy3"}; !slices.Equal(lists[model.BackendOpencode], want) {
		t.Errorf("opencode = %q, want %q", lists[model.BackendOpencode], want)
	}
	if len(lists) != 1 {
		t.Errorf("lists = %v, want opencode's only", lists)
	}
	if want := []model.Backend{model.BackendCodex, model.BackendAgy}; !slices.Equal(failed, want) {
		t.Errorf("failed = %q, want %q (claude has no list, so it never fails)", failed, want)
	}
}

// #547: init's discovery is one line, routes per installed CLI in the
// router's preference order, the listed models no route runs counted, not
// named, and a failed list said once.
func TestDiscoverySummary(t *testing.T) {
	r := router.Router{
		"claude/opus":         {Backend: model.BackendClaude, CLIModel: "opus"},
		"claude/sonnet":       {Backend: model.BackendClaude, CLIModel: "sonnet"},
		"codex/gpt":           {Backend: model.BackendCodex, CLIModel: "gpt"},
		"opencode-go/kimi-k3": {Backend: model.BackendOpencode, CLIModel: "opencode-go/kimi-k3"},
	}
	got := DiscoverySummary(onlyInstalled(model.BackendOpencode, model.BackendCodex, model.BackendClaude),
		opencodeListed, []model.Backend{model.BackendCodex}, r)
	want := "claude 2 routes · codex 1 packaged route (could not list its models) · " +
		"opencode 1 route, 2 listed models not routed — see `orch router refresh`"
	if got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
	if got := DiscoverySummary(onlyInstalled(model.BackendClaude), nil, nil, r); got != "claude 2 routes" {
		t.Errorf("nothing listed or failed, summary = %q, want the routes alone", got)
	}
	if got := DiscoverySummary(onlyInstalled(model.BackendGemini, model.BackendClaude), nil, nil, r); got != "claude 2 routes" {
		t.Errorf("gemini has no route and lists nothing, summary = %q, want claude's alone", got)
	}
	if got := DiscoverySummary(onlyInstalled(), nil, nil, r); got != "" {
		t.Errorf("no CLI installed, summary = %q, want none", got)
	}
}

// A kept route whose escalation_model is a dropped route loses the
// escalation, not the route: router.Load refuses an escalation to a key the
// file lacks, and seeding one would break the project's router.
func TestAvailableClearsEscalationToADroppedRoute(t *testing.T) {
	root := t.TempDir()
	if _, err := Run(Options{Root: root, NoSampleTask: true}); err != nil {
		t.Fatal(err)
	}
	// opencode-go/mimo-v2.5 escalates to opencode-go/qwen3.7-plus, not listed.
	lists := ModelLists{model.BackendOpencode: {"opencode-go/mimo-v2.5"}}
	if _, err := SeedInstalledRoutes(root, onlyInstalled(model.BackendOpencode), lists); err != nil {
		t.Fatal(err)
	}
	rtr, err := router.Load(filepath.Join(root, ".orchestrator", "model_router.yaml"))
	if err != nil {
		t.Fatalf("the seeded router does not load: %v", err)
	}
	e, ok := rtr["opencode-go/mimo-v2.5"]
	if !ok {
		t.Fatal("opencode-go/mimo-v2.5 not seeded")
	}
	if e.EscalationModel != nil {
		t.Errorf("escalation_model = %q, a route that was not seeded", *e.EscalationModel)
	}
	if e.FallbackCLIModel == nil || *e.FallbackCLIModel != "opencode-go/mimo-v2.5-pro" {
		t.Errorf("fallback_cli_model lost: %v", e.FallbackCLIModel)
	}
}

// What `opencode models` listed on an account with only opencode's free
// models: none is a packaged route's model.
var opencodeFreeListed = ModelLists{model.BackendOpencode: {
	"opencode/beam-free", "opencode/big-pickle", "opencode/deepseek-v4.1-flash-free", "opencode/mimo-v2.6-flash-free",
}}

// A CLI whose list no packaged route runs is unserved; orch picks nothing
// for it, a paid model listed first or a "free" one after it alike: it does
// not know what either costs.
func TestUnservedCLIsGetNoModelUnlessChosen(t *testing.T) {
	packaged, err := PackagedRouter()
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := opencodeFreeListed.Available(packaged)
	if got := opencodeFreeListed.Unserved(kept); !slices.Equal(got[model.BackendOpencode], opencodeFreeListed[model.BackendOpencode]) {
		t.Errorf("unserved = %v, want opencode's list", got)
	}
	kept, _ = opencodeListed.Available(packaged)
	if got := opencodeListed.Unserved(kept); len(got) != 0 {
		t.Errorf("unserved = %v for a CLI that runs packaged routes", got)
	}
	paidFirst := ModelLists{model.BackendOpencode: {"acme/paid-pro", "acme/tiny-free"}}
	tiers, err := InstalledTierDefaults(onlyInstalled(model.BackendOpencode), paidFirst)
	if err != nil {
		t.Fatal(err)
	}
	if len(tiers) != 0 {
		t.Errorf("tier defaults = %v, want none: orch must not pick a model it cannot price", tiers)
	}
	root := t.TempDir()
	if _, err := Run(Options{Root: root, NoSampleTask: true}); err != nil {
		t.Fatal(err)
	}
	if keys, err := SeedInstalledRoutes(root, onlyInstalled(model.BackendOpencode), paidFirst); err != nil || len(keys) != 0 {
		t.Errorf("seeded %q, %v; want nothing", keys, err)
	}
}

func TestParseModelChoices(t *testing.T) {
	got, err := ParseModelChoices([]string{"opencode=opencode/big-pickle"}, opencodeFreeListed, nil)
	if err != nil || got[model.BackendOpencode] != "opencode/big-pickle" {
		t.Fatalf("got %v, %v", got, err)
	}
	for _, bad := range [][]string{
		{"opencode/big-pickle"},
		{"opencode=opencode/not-listed"},
		{"claude=opus"},
		{"opencode=opencode/big-pickle", "opencode=opencode/beam-free"},
	} {
		if _, err := ParseModelChoices(bad, opencodeFreeListed, nil); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	_, err = ParseModelChoices([]string{"opencode=opencode/not-listed"}, opencodeFreeListed, nil)
	if err == nil || !strings.Contains(err.Error(), "opencode/big-pickle") {
		t.Errorf("err = %v, want the models it lists", err)
	}
}

func TestChosenTierDefaultsFillOnlyEmptyTiers(t *testing.T) {
	chosen := map[model.Backend]string{model.BackendOpencode: "acme/zeta-free"}
	got := ChosenTierDefaults(nil, chosen)
	for _, tier := range []string{"premium", "standard", "cheap"} {
		if got[tier] != "opencode/zeta-free" {
			t.Errorf("%s = %q, want the chosen route", tier, got[tier])
		}
	}
	got = ChosenTierDefaults(map[string]string{"premium": "claude/opus"}, chosen)
	if got["premium"] != "claude/opus" || got["cheap"] != "opencode/zeta-free" {
		t.Errorf("defaults = %v, want premium kept and the rest chosen", got)
	}
}

// Review of #633: a template writes no sample task, and the tier defaults
// named a route only the sample task wrote. The chosen route is written
// either way, keyed by the CLI even when the model's namespace differs.
func TestRunWritesTheChosenRouteWithATemplate(t *testing.T) {
	root := t.TempDir()
	chosen := map[model.Backend]string{model.BackendOpencode: "acme/zeta-free"}
	if _, err := Run(Options{Root: root, Template: "python-api", Chosen: chosen, TierDefaults: ChosenTierDefaults(nil, chosen)}); err != nil {
		t.Fatal(err)
	}
	rtr, err := router.Load(filepath.Join(root, ".orchestrator", "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := rtr["opencode/zeta-free"]; !ok || e.Backend != model.BackendOpencode || e.CLIModel != "acme/zeta-free" {
		t.Errorf("router lacks the chosen route: %v", rtr["opencode/zeta-free"])
	}
	raw, err := os.ReadFile(filepath.Join(root, "tasks.json")) // #nosec G304 -- the test's own project
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"default_cheap_model": "opencode/zeta-free"`) {
		t.Errorf("tasks.json does not default to the chosen route:\n%s", raw)
	}
}

func TestRunRoutesTheSampleTaskOnTheChosenModel(t *testing.T) {
	root := t.TempDir()
	chosen := map[model.Backend]string{model.BackendOpencode: "opencode/big-pickle"}
	res, err := Run(Options{Root: root, Models: opencodeFreeListed, Chosen: chosen, TierDefaults: ChosenTierDefaults(nil, chosen)})
	if err != nil {
		t.Fatal(err)
	}
	if res.SampleTask == "" {
		t.Fatal("no sample task")
	}
	raw, err := os.ReadFile(filepath.Join(root, ".orchestrator", "model_router.yaml")) // #nosec G304 -- the test's own project
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "opencode/big-pickle:"); n != 1 {
		t.Errorf("the chosen route is in the router %d times, want once:\n%s", n, raw)
	}
}

// Init's summary says why the CLI has no model, that orch does not know the
// cost, and how to choose one.
func TestDiscoverySummaryAsksToChooseForAnUnservedCLI(t *testing.T) {
	got := DiscoverySummary(onlyInstalled(model.BackendOpencode), opencodeFreeListed, nil, router.Router{})
	want := "opencode lists 4 models, no orch route runs any, and orch does not know their cost: " +
		"choose one with `orch init --model opencode=<model>` (e.g. opencode/beam-free) — see `orch router refresh`"
	if got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}
