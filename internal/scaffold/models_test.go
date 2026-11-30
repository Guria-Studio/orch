package scaffold

import (
	"context"
	"os"
	"path/filepath"
	"slices"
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
		"agy":      `exec /bin/sleep 30`,
		"codex":    `echo 'not logged in'; exit 1`,
		"claude":   `exit 0`,
	})
	prev := discoverTimeout
	discoverTimeout = 300 * time.Millisecond
	t.Cleanup(func() { discoverTimeout = prev })

	start := time.Now()
	lists, failed := DiscoverModels(context.Background(), router.OnPath)
	if d := time.Since(start); d > 5*time.Second {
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

// A CLI whose list no packaged route runs used to leave the project with no
// model for it at all: init named no default and wrote no sample task, and
// the smoke refused to run it. It gets one cheap route on a model it lists,
// of a family orch already routes on that CLI when one is listed.
func TestWithListedRouteRoutesACLINoRouteRuns(t *testing.T) {
	packaged, err := PackagedRouter()
	if err != nil {
		t.Fatal(err)
	}
	kept, _ := opencodeFreeListed.Available(packaged)
	got, added := opencodeFreeListed.WithListedRoute(kept)
	const key = "opencode/deepseek-v4.1-flash-free"
	if !slices.Equal(added, []string{key}) {
		t.Fatalf("added %q, want [%s]", added, key)
	}
	e := got[key]
	if e.Backend != model.BackendOpencode || e.CLIModel != "opencode/deepseek-v4.1-flash-free" || e.Tier != model.TierCheap || e.IsPremium {
		t.Errorf("route = %+v, want a cheap opencode route on the listed model", e)
	}
	if len(got) != len(kept)+1 {
		t.Errorf("%d routes, want the %d kept and the new one", len(got), len(kept))
	}

	// No listed model of a family orch routes: the CLI's first.
	odd := ModelLists{model.BackendOpencode: {"acme/zeta-free", "acme/alpha-free"}}
	kept, _ = odd.Available(packaged)
	if _, added := odd.WithListedRoute(kept); !slices.Equal(added, []string{"opencode/zeta-free"}) {
		t.Errorf("added %q, want the first listed model", added)
	}
	// A CLI that still runs a packaged route gets nothing new.
	kept, _ = opencodeListed.Available(packaged)
	if _, added := opencodeListed.WithListedRoute(kept); len(added) != 0 {
		t.Errorf("added %q to a CLI that already has routes", added)
	}
}

func TestInstalledTierDefaultsRouteAFreeOnlyCLI(t *testing.T) {
	got, err := InstalledTierDefaults(onlyInstalled(model.BackendOpencode), opencodeFreeListed)
	if err != nil {
		t.Fatal(err)
	}
	if got["cheap"] != "opencode/deepseek-v4.1-flash-free" {
		t.Errorf("tier defaults = %v, want cheap on the listed free model", got)
	}
}

// The sample task runs on the listed model, and the project's router carries
// its route: it is in no packaged router a dispatch could fall back on.
func TestRunRoutesTheSampleTaskOnAListedModel(t *testing.T) {
	root := t.TempDir()
	tiers, err := InstalledTierDefaults(onlyInstalled(model.BackendOpencode), opencodeFreeListed)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Run(Options{Root: root, TierDefaults: tiers, Models: opencodeFreeListed})
	if err != nil {
		t.Fatal(err)
	}
	if res.SampleTask == "" {
		t.Fatal("no sample task")
	}
	rtr, err := router.Load(filepath.Join(root, ".orchestrator", "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if e, ok := rtr["opencode/deepseek-v4.1-flash-free"]; !ok || e.CLIModel != "opencode/deepseek-v4.1-flash-free" {
		t.Errorf("project router lacks the listed route: %v", rtr)
	}
}

func TestSeedInstalledRoutesRoutesAFreeOnlyCLI(t *testing.T) {
	root := t.TempDir()
	if _, err := Run(Options{Root: root, NoSampleTask: true}); err != nil {
		t.Fatal(err)
	}
	keys, err := SeedInstalledRoutes(root, onlyInstalled(model.BackendOpencode), opencodeFreeListed)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(keys, []string{"opencode/deepseek-v4.1-flash-free"}) {
		t.Errorf("seeded %q, want the listed route", keys)
	}
}

// A route orch made from a CLI's list is named in init's summary, so the
// operator knows orch picked that model and can change it.
func TestDiscoverySummaryNamesAPickedModel(t *testing.T) {
	r := router.Router{"opencode/deepseek-v4.1-flash-free": {
		Backend: model.BackendOpencode, CLIModel: "opencode/deepseek-v4.1-flash-free", Tier: model.TierCheap,
	}}
	got := DiscoverySummary(onlyInstalled(model.BackendOpencode), opencodeFreeListed, nil, r)
	want := "opencode 1 route (no orch route runs a model it lists: picked opencode/deepseek-v4.1-flash-free from its list), " +
		"3 listed models not routed — see `orch router refresh`"
	if got != want {
		t.Errorf("summary =\n%s\nwant\n%s", got, want)
	}
}
