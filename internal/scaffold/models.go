package scaffold

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/router"
)

// ModelLists is, per backend, the models its CLI said it runs now (#397). A
// backend missing from it is unknown — no model list, or the CLI could not
// give one — and keeps every packaged route.
type ModelLists map[model.Backend][]string

// discoverTimeout bounds a CLI's list where a person waits for it (init and
// start, before a question); a variable so a test can cut off the one that
// hangs without racing the ones that answer.
var discoverTimeout = func(model.Backend) time.Duration { return 5 * time.Second }

// patientTimeout bounds it for a command nobody waits on in a screen (doctor,
// router refresh): a list that takes 2 s can take many times that on a loaded
// machine.
var patientTimeout = func(model.Backend) time.Duration { return time.Minute }

// ListFailures is, per installed CLI asked for its models, why it gave none.
type ListFailures map[model.Backend]error

type dirKey struct{}

// WithDir has the model lists asked in dir: opencode reads the providers of
// the configuration of the project it stands in.
func WithDir(ctx context.Context, dir string) context.Context {
	return context.WithValue(ctx, dirKey{}, dir)
}

// DiscoverModels asks each installed CLI that has a model list (opencode,
// agy, codex; see providers.ModelLister) for it, all at once, each cut off at
// discoverTimeout. A CLI that fails, hangs or prints nothing readable is left
// out of lists and named in failed, by router.BackendPreference: init goes on
// with its packaged routes and says so.
func DiscoverModels(ctx context.Context, installed func(model.Backend) bool) (lists ModelLists, failed []model.Backend) {
	lists, why := discover(ctx, installed, discoverTimeout)
	return lists, why.Backends()
}

// DiscoverModelsForChoice is DiscoverModels keeping why each list is missing,
// for ParseModelChoices to say.
func DiscoverModelsForChoice(ctx context.Context, installed func(model.Backend) bool) (ModelLists, ListFailures) {
	return discover(ctx, installed, discoverTimeout)
}

// DiscoverModelsPatiently is DiscoverModelsForChoice for a command nobody
// waits on in a screen.
func DiscoverModelsPatiently(ctx context.Context, installed func(model.Backend) bool) (ModelLists, ListFailures) {
	return discover(ctx, installed, patientTimeout)
}

// Backends is the CLIs that failed, by router.BackendPreference.
func (f ListFailures) Backends() []model.Backend {
	var out []model.Backend
	for _, b := range router.BackendPreference {
		if f[b] != nil {
			out = append(out, b)
		}
	}
	return out
}

func discover(ctx context.Context, installed func(model.Backend) bool, limit func(model.Backend) time.Duration) (lists ModelLists, why ListFailures) {
	got := make([][]string, len(router.BackendPreference))
	errs := make([]error, len(router.BackendPreference))
	var wg sync.WaitGroup
	for i, b := range router.BackendPreference {
		p, err := providers.Get(b)
		if err != nil || !installed(b) {
			continue
		}
		l, ok := p.(providers.ModelLister)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			got[i], errs[i] = listModels(ctx, l, limit(b))
		}()
	}
	wg.Wait()
	for i, b := range router.BackendPreference {
		switch {
		case errs[i] != nil:
			if why == nil {
				why = ListFailures{}
			}
			why[b] = errs[i]
		case len(got[i]) > 0:
			if lists == nil {
				lists = ModelLists{}
			}
			lists[b] = got[i]
		}
	}
	return lists, why
}

// ModelListOutput is what b's model list prints, for a reader that wants more
// of it than the ids; as patient as DiscoverModelsPatiently.
func ModelListOutput(ctx context.Context, b model.Backend) ([]byte, error) {
	p, err := providers.Get(b)
	if err != nil {
		return nil, err
	}
	l, ok := p.(providers.ModelLister)
	if !ok {
		return nil, fmt.Errorf("%s has no command that lists its models", b)
	}
	return listOutput(ctx, l, patientTimeout(b))
}

// listModels runs one CLI's model list. The error says which of the ways it
// gave none, and names the command.
func listModels(ctx context.Context, l providers.ModelLister, timeout time.Duration) ([]string, error) {
	out, err := listOutput(ctx, l, timeout)
	if err != nil {
		return nil, err
	}
	ids := l.ParseModels(out)
	if len(ids) == 0 {
		return nil, fmt.Errorf("`%s` listed no model orch can read", strings.Join(l.ModelsArgv(), " "))
	}
	return ids, nil
}

// listOutput is the list as the CLI printed it.
func listOutput(ctx context.Context, l providers.ModelLister, timeout time.Duration) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	argv := l.ModelsArgv()
	// ctx's environment, where the CLI and what it starts are (router.WithEnv).
	bin, err := router.LookPath(ctx, argv[0])
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin, argv[1:]...) // #nosec G204 -- a fixed argv from the adapter
	cmd.Env = router.EnvFrom(ctx)                     // nil is this process's own
	cmd.Dir, _ = ctx.Value(dirKey{}).(string)         // "" is this process's own
	// A child that leaves a grandchild holding stdout must not hold init.
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	_, onStderr := l.(providers.StderrModelLister)
	if onStderr {
		cmd.Stderr = &stderr
	}
	out, err := cmd.Output()
	command := "`" + strings.Join(argv, " ") + "`"
	if errors.Is(ctx.Err(), context.DeadlineExceeded) && err != nil {
		return nil, fmt.Errorf("%s took longer than %d s to list its models (%s)", argv[0], int(timeout.Seconds()), command)
	}
	if err != nil {
		said := stderr.String()
		var exit *exec.ExitError
		if !onStderr && errors.As(err, &exit) {
			said = string(exit.Stderr)
		}
		if line := lastLine(said); line != "" {
			return nil, fmt.Errorf("%s failed: %w: %s", command, err, line)
		}
		return nil, fmt.Errorf("%s failed: %w", command, err)
	}
	if stderr.Len() > 0 {
		out = stderr.Bytes()
	}
	return out, nil
}

// lastLine is the last line of text that says something, at most 200 bytes.
func lastLine(text string) string {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	line := strings.TrimSpace(lines[len(lines)-1])
	if len(line) > 200 {
		line = strings.ToValidUTF8(line[:200], "")
	}
	return line
}

// noList is why there is no list of b's models to choose from.
func noList(b model.Backend, why ListFailures) error {
	if err := why[b]; err != nil {
		return err
	}
	p, err := providers.Get(b)
	if err != nil {
		return fmt.Errorf("orch knows no CLI named %s", b)
	}
	if _, ok := p.(providers.ModelLister); !ok {
		return fmt.Errorf("%s has no command that lists its models; its routes are the packaged ones", b)
	}
	if !router.OnPath(b) {
		return fmt.Errorf("%s is not installed (not on PATH)", b)
	}
	return fmt.Errorf("this command does not use %s, so its models were not listed", b)
}

// Available is r without the routes whose CLI listed its models but not the
// route's cli_model; dropped names those, sorted. Tier, effort and fallbacks
// still come from r: a list only says what is there.
func (l ModelLists) Available(r router.Router) (kept router.Router, dropped []string) {
	kept = router.Router{}
	for k, e := range r {
		if listed, ok := l[e.Backend]; ok && !slices.Contains(listed, e.CLIModel) {
			dropped = append(dropped, k)
			continue
		}
		kept[k] = e
	}
	// An escalation to a dropped route goes with it: router.Load refuses an
	// escalation_model the file does not route.
	for k, e := range kept {
		if e.EscalationModel != nil && slices.Contains(dropped, *e.EscalationModel) {
			e.EscalationModel = nil
			kept[k] = e
		}
	}
	slices.Sort(dropped)
	return kept, dropped
}

// Unserved is, per CLI that listed its models, its list when r runs none of
// them: an account with only a provider's free models matches no packaged
// route. orch does not pick one: it cannot tell what a model costs, so the
// operator chooses (ParseModelChoices).
func (l ModelLists) Unserved(r router.Router) map[model.Backend][]string {
	out := map[model.Backend][]string{}
	for b, listed := range l {
		if len(listed) > 0 && !slices.ContainsFunc(r.Keys(), func(k string) bool { return r[k].Backend == b }) {
			out[b] = listed
		}
	}
	return out
}

// ChosenRoute is the route for the model id the operator chose for b: keyed
// by the CLI and the model's last path segment, standard tier, not premium —
// a tier is what the operator named, not a price orch knows.
//
// An acp route keeps the whole id, agent and model: two agents may run the
// same model name.
func ChosenRoute(b model.Backend, id string) (string, model.RouteEntry) {
	if b == model.BackendACP {
		return "acp/" + id, model.RouteEntry{Backend: b, CLIModel: id, Tier: model.TierStandard}
	}
	return string(b) + "/" + id[strings.LastIndex(id, "/")+1:],
		model.RouteEntry{Backend: b, CLIModel: id, Tier: model.TierStandard}
}

// WithChosen is r with the operator's chosen routes added.
func WithChosen(r router.Router, chosen map[model.Backend]string) router.Router {
	out := router.Router{}
	for k, e := range r {
		out[k] = e
	}
	for b, id := range chosen {
		k, e := ChosenRoute(b, id)
		out[k] = e
	}
	return out
}

// ParseModelChoices reads --model CLI=MODEL values: each MODEL must be one
// its CLI listed, and each CLI named once.
func ParseModelChoices(values []string, lists ModelLists, why ListFailures) (map[model.Backend]string, error) {
	out := map[model.Backend]string{}
	for _, v := range values {
		cli, id, ok := strings.Cut(v, "=")
		if !ok || cli == "" || id == "" {
			return nil, fmt.Errorf("--model %q: want CLI=MODEL, e.g. --model opencode=opencode/big-pickle", v)
		}
		b := model.Backend(cli)
		if _, dup := out[b]; dup {
			return nil, fmt.Errorf("--model names %s twice", cli)
		}
		if b == model.BackendACP {
			// An ACP agent's models are known only once a session is open;
			// the bridge checks the choice when it runs.
			out[b] = id
			continue
		}
		listed, ok := lists[b]
		if !ok {
			return nil, fmt.Errorf("--model %s: %w", v, noList(b, why))
		}
		if !slices.Contains(listed, id) {
			return nil, fmt.Errorf("--model %s: %s does not list %q; it lists %s", v, cli, id, strings.Join(listed, ", "))
		}
		out[b] = id
	}
	return out, nil
}

// ChosenTierDefaults fills the tiers defaults leaves empty with a chosen
// route, the first by CLI preference: on a machine where it is the only
// model, every tier runs on it.
func ChosenTierDefaults(defaults map[string]string, chosen map[model.Backend]string) map[string]string {
	out := map[string]string{}
	for k, v := range defaults {
		out[k] = v
	}
	for _, b := range router.BackendPreference {
		id, ok := chosen[b]
		if !ok {
			continue
		}
		k, _ := ChosenRoute(b, id)
		for _, tier := range []string{"premium", "standard", "cheap"} {
			if out[tier] == "" {
				out[tier] = k
			}
		}
	}
	return out
}

// Unrouted is, per backend that listed its models, the ones no route in r
// runs, in the CLI's order.
func (l ModelLists) Unrouted(r router.Router) map[model.Backend][]string {
	out := map[model.Backend][]string{}
	for b, listed := range l {
		for _, m := range listed {
			routed := false
			for _, e := range r {
				if e.Backend == b && e.CLIModel == m {
					routed = true
					break
				}
			}
			if !routed {
				out[b] = append(out[b], m)
			}
		}
	}
	return out
}

// DiscoverySummary is what init and start say about the discovery (#547):
// one line, per installed CLI the routes r (the project's router) gives it,
// how many of the models it lists no route runs, or that its list failed.
// The models themselves are `orch router refresh`'s to show. Empty when no
// CLI is installed.
func DiscoverySummary(installed func(model.Backend) bool, lists ModelLists, failed []model.Backend, r router.Router) string {
	var parts []string
	detail := false
	unserved := lists.Unserved(r)
	for _, b := range router.BackendPreference {
		if !installed(b) {
			continue
		}
		routes := 0
		for _, e := range r {
			if e.Backend == b {
				routes++
			}
		}
		if slices.Contains(failed, b) {
			parts = append(parts, fmt.Sprintf("%s %s (could not list its models)", b, plural(routes, "packaged route")))
			detail = true
			continue
		}
		if listed, ok := unserved[b]; ok {
			parts = append(parts, fmt.Sprintf("%s lists %s, no orch route runs any, and orch does not know their cost: "+
				"choose one with `orch init --model %s=<model>` (e.g. %s)", b, plural(len(listed), "model"), b, listed[0]))
			detail = true
			continue
		}
		routed := plural(routes, "route")
		unrouted := len(ModelLists{b: lists[b]}.Unrouted(r)[b])
		switch {
		case unrouted > 0:
			parts = append(parts, fmt.Sprintf("%s %s, %s not routed", b, routed, plural(unrouted, "listed model")))
			detail = true
		case routes > 0:
			// A CLI with no route and nothing listed has nothing to say.
			parts = append(parts, fmt.Sprintf("%s %s", b, routed))
		}
	}
	line := strings.Join(parts, " · ")
	if detail {
		line += " — see `orch router refresh`"
	}
	return line
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
