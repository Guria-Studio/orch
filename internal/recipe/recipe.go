// Package recipe applies one of F31's three recipes to a project: a one-time
// write of ordinary keys and routes. No file records which recipe it was, so
// every piece is changed where it already lives.
package recipe

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// Name is a recipe.
type Name string

// The three recipes.
const (
	Simple   Name = "simple"
	Economic Name = "economic"
	Own      Name = "own"
)

// Default is the preselected one (the owner's decision 4).
const Default = Simple

// DefaultWorkBranch is where Economic and Own have finished tasks land.
const DefaultWorkBranch = "orch/work"

// economicCap is the Economic recipe's `opencode` budget, tokens a day (the
// owner's decision 1): the packaged one stops after 3 or 4 tasks.
const economicCap = 20_000_000

const (
	keyLimitNote = "Put a credit limit on the OpenRouter key: orch cannot check that it has one, " +
		"and without it a day of failing tasks spends up to this project's cap at the model's price."
	ocrNote = "Open Code Review needs its own setup and your approval (`orch approve ocr`); " +
		"until then another AI reviews every task and spends its quota."
)

// planners are the CLIs that take the big tasks.
var planners = []model.Backend{model.BackendClaude, model.BackendCodex}

// plan is what a recipe writes. The zero value writes nothing: Simple is what
// `orch init` writes already, with no fixed reviewer (the owner's decision 5).
type plan struct {
	executor    model.Backend // of the small route
	reviewer    string
	ocrProvider string // "" is the name the person gives
	perProvider int
	cap         int      // the executor's daily tokens, 0 to leave it
	uncap       bool     // the executor's budget entry goes
	notes       []string // said once, whatever was set
}

var plans = map[Name]plan{
	Simple: {},
	Economic: {executor: model.BackendOpencode, reviewer: "ocr", ocrProvider: config.DefaultOCRProvider,
		perProvider: 3, cap: economicCap, notes: []string{keyLimitNote}},
	Own: {executor: model.BackendPi, reviewer: "ocr", perProvider: 1, uncap: true},
}

// Request is one application of a recipe.
type Request struct {
	Recipe Name
	Root   string
	// New is a project `orch init` has just written: the recipe's values
	// replace what is there. Otherwise only packaged values are replaced.
	New bool
	// Exec is the model of the small route, as its CLI lists it.
	Exec string
	// Review is the model that reviews, as OCR's provider names it.
	Review string
	// OCRProvider is the provider's name in OCR's settings; Own only.
	OCRProvider string
	// WorkBranch is where tasks land; "" is DefaultWorkBranch.
	WorkBranch string
	// Installed says which CLIs there are.
	Installed func(model.Backend) bool
	// Lists is the models each CLI listed; a CLI absent from it keeps every
	// packaged route.
	Lists scaffold.ModelLists
}

// BaseBranch is the branch Economic and Own have tasks land on.
func (r Request) BaseBranch() string {
	if r.WorkBranch == "" {
		return DefaultWorkBranch
	}
	return r.WorkBranch
}

// Key is one key or route the recipe set or left.
type Key struct {
	Name string
	Set  bool
	Note string
}

// Report is what Apply did.
type Report struct {
	Keys  []Key
	Notes []string
}

func (r *Report) set(name, note string)  { r.Keys = append(r.Keys, Key{name, true, note}) }
func (r *Report) left(name, note string) { r.Keys = append(r.Keys, Key{name, false, note}) }

// target is what Apply reads and will write.
type target struct {
	root, dir  string
	config     config.Config
	written    map[string]any // config.yaml as written, no defaults
	routerPath string
	routes     router.Router
}

// Apply writes req's recipe into the project at req.Root. Nothing is written
// when the recipe is refused.
func Apply(req Request) (rep Report, err error) {
	want, provider, review, err := resolve(req)
	if err != nil || want.executor == "" {
		return rep, err
	}

	p, err := readTarget(req.Root)
	if err != nil {
		return rep, err
	}
	routes, small, err := planRoutes(&rep, req, want, p)
	if err != nil {
		return rep, err
	}
	routerText, err := appendRoutes(p.routerPath, routes)
	if err != nil {
		return rep, err
	}
	values := planConfig(&rep, req, want, provider, review, p)
	configPath := filepath.Join(p.dir, "config.yaml")
	// A file that is a link is written where it leads, and stays a link.
	configYAML, routerPath := linkTarget(configPath), linkTarget(p.routerPath)
	tasks := linkTarget(filepath.Join(p.root, "tasks.json"))
	// Planned before the first write: a budgets.yaml orch cannot edit
	// refuses the whole recipe.
	budgetsPath := linkTarget(budget.ResolvePath(p.root, configPath, p.config.BudgetsConfig))
	budgets, err := planBudgets(&rep, req, want, budgetsPath)
	if err != nil {
		return rep, err
	}

	// Everything was planned; a write that still fails puts the others back.
	restore, err := keep(routerPath, configYAML, budgetsPath, tasks)
	if err != nil {
		return rep, err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, restore())
		}
	}()

	if routerText != nil {
		if err := replaceFile(routerPath, routerText); err != nil {
			return rep, fmt.Errorf("write %s: %w", p.routerPath, err)
		}
	}
	if len(values) > 0 {
		if err := config.Set(configYAML, p.root, values); err != nil {
			return rep, err
		}
	}
	if req.New {
		if err := makeWorkBranch(&rep, p.root, req.BaseBranch()); err != nil {
			return rep, err
		}
	}
	if budgets.write != nil {
		if err := budgets.write(); err != nil {
			return rep, err
		}
	}
	if req.New && small != "" {
		if err := moveSample(&rep, tasks, small); err != nil {
			return rep, err
		}
	}
	if budgets.raised {
		for _, k := range p.routes.Keys() {
			if e := p.routes[k]; e.Backend == want.executor && !e.SmallTasks() {
				rep.Notes = append(rep.Notes, fmt.Sprintf("The route %s now shares %s's higher cap.", k, want.executor))
			}
		}
	}
	rep.Notes = append(rep.Notes, want.notes...)
	return rep, nil
}

// keep remembers the files at paths as they are; restore writes back those
// that changed since, and removes those that were not there.
func keep(paths ...string) (restore func() error, err error) {
	was := map[string][]byte{} // nil: not there
	for _, path := range paths {
		body, err := os.ReadFile(path) // #nosec G304 -- the project's own files
		switch {
		case errors.Is(err, os.ErrNotExist):
			was[path] = nil
		case err != nil:
			return nil, fmt.Errorf("read %s: %w", path, err)
		default:
			was[path] = append([]byte{}, body...)
		}
	}
	return func() error {
		var failed error
		for path, body := range was {
			now, err := os.ReadFile(path) // #nosec G304 -- as above
			switch {
			case body == nil:
				if err = os.Remove(path); errors.Is(err, os.ErrNotExist) {
					err = nil
				}
			case err == nil && bytes.Equal(now, body):
				continue
			default:
				err = replaceFile(path, body)
			}
			if err != nil {
				failed = errors.Join(failed, fmt.Errorf("put %s back as it was: %w", path, err))
			}
		}
		return failed
	}, nil
}

// linkTarget is where a write to path lands: through its links, one left
// dangling included.
func linkTarget(path string) string {
	for range 40 {
		to, err := os.Readlink(path)
		if err != nil {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(path), to)
		}
		path = to
	}
	return path
}

// replaceFile writes body beside path and renames it into place, so that a
// full disk leaves the old file whole. path is not a link (linkTarget).
func replaceFile(path string, body []byte) error {
	mode := os.FileMode(0o600)
	if st, err := os.Stat(path); err == nil {
		mode = st.Mode().Perm()
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // a no-op once renamed
	_, err = tmp.Write(body)
	if err = errors.Join(err, tmp.Close()); err != nil {
		return err
	}
	if err := os.Chmod(tmp.Name(), mode); err != nil { // #nosec G302 -- the mode the file had
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// resolve is the recipe's plan and its reviewer, or why it is refused.
func resolve(req Request) (want plan, provider, review string, err error) {
	want, ok := plans[req.Recipe]
	if !ok {
		return want, "", "", fmt.Errorf("no recipe named %q: simple, economic or own", req.Recipe)
	}
	if want.executor == "" {
		if req.Exec != "" || req.Review != "" || req.OCRProvider != "" || req.WorkBranch != "" {
			return want, "", "", fmt.Errorf("the %s recipe takes no model, provider or work branch", req.Recipe)
		}
		return want, "", "", nil
	}
	if !slices.ContainsFunc(planners, req.Installed) {
		return want, "", "", fmt.Errorf("the %s recipe needs claude or codex: a task handed over, and a package's closing task, would have nowhere to go", req.Recipe)
	}
	provider = strings.TrimSpace(req.OCRProvider)
	if provider == "" {
		provider = want.ocrProvider
	}
	review = req.Review
	// OpenRouter's key is what Economic is about, as the wizard offers it.
	if want.executor == model.BackendOpencode && req.Exec != "" && !strings.HasPrefix(req.Exec, config.DefaultOCRProvider+"/") {
		return want, "", "", fmt.Errorf("the %s recipe takes one of OpenRouter's models (%s/…), not %s", req.Recipe, config.DefaultOCRProvider, req.Exec)
	}
	if provider == config.DefaultOCRProvider {
		review = strings.TrimPrefix(review, provider+"/")
	}
	if err := branchProblem(req.BaseBranch()); err != nil {
		return want, "", "", err
	}
	switch {
	case req.Exec == "":
		err = fmt.Errorf("the %s recipe needs the model that does the small tasks (--exec)", req.Recipe)
	case review == "":
		err = fmt.Errorf("the %s recipe needs the model that reviews (--review)", req.Recipe)
	case provider == "":
		err = fmt.Errorf("the %s recipe needs the name of the provider in Open Code Review's settings (--ocr-provider)", req.Recipe)
	case req.Exec == review || req.Exec == provider+"/"+review:
		err = fmt.Errorf("%s would review its own work: give the reviewer another model", req.Exec)
	}
	return want, provider, review, err
}

// Check says why req would be refused, writing nothing: what Apply refuses,
// and a model its CLI does not list in req.Lists.
func Check(req Request) error {
	want, provider, review, err := resolve(req)
	if err != nil || want.executor == "" {
		return err
	}
	cli := string(want.executor)
	listed := Models(want.executor, req.Lists[want.executor])
	if len(listed) == 0 {
		if !req.Installed(want.executor) {
			return fmt.Errorf("%s is not installed", cli)
		}
		return NoModel(want.executor)
	}
	models := []string{req.Exec}
	// OpenRouter's models are the ones opencode lists under it; a server's own
	// provider in OCR's settings has no list orch can read.
	if want.executor == model.BackendOpencode && provider == config.DefaultOCRProvider {
		models = append(models, provider+"/"+review)
	}
	for _, m := range models {
		if !slices.Contains(listed, m) {
			return fmt.Errorf("%s does not list %s: `%s` shows what it does", cli, m, ListCommand(want.executor))
		}
	}
	return nil
}

// Models are those of b's list that its recipe can use: OpenRouter's for
// opencode, all of pi's.
func Models(b model.Backend, listed []string) []string {
	if b != model.BackendOpencode {
		return listed
	}
	return slices.DeleteFunc(slices.Clone(listed), func(m string) bool { return !strings.HasPrefix(m, config.DefaultOCRProvider+"/") })
}

// NoModel says the CLI of a recipe lists nothing it can use.
func NoModel(b model.Backend) error {
	what := "no model"
	if b == model.BackendOpencode {
		what = "no OpenRouter model"
	}
	return fmt.Errorf("%s lists %s: %s", b, what, LoginHint(b))
}

// Executor is the CLI that does the small tasks of a recipe, "" for Simple.
func Executor(name Name) model.Backend { return plans[name].executor }

// LoginHint is what to do about a CLI that lists no model.
func LoginHint(b model.Backend) string {
	if b == model.BackendPi {
		return "add your server to pi's `models.json`, or log in with `/login` inside pi"
	}
	return "log in with `opencode auth login`"
}

// ListCommand is the command that lists a recipe's models.
func ListCommand(b model.Backend) string {
	if b == model.BackendPi {
		return "pi --list-models"
	}
	return "opencode models"
}

func readTarget(root string) (target, error) {
	p := target{root: root, dir: filepath.Join(root, ".orchestrator"), written: map[string]any{}}
	p.routerPath = filepath.Join(p.dir, "model_router.yaml")
	path := filepath.Join(p.dir, "config.yaml")
	res, err := config.Load(path, root)
	if err != nil {
		return p, err
	}
	p.config = res.Config
	raw, err := os.ReadFile(path) // #nosec G304 -- the project's own config
	if err != nil {
		return p, fmt.Errorf("read %s: %w", path, err)
	}
	// Loaded above, so it parses; a duplicated block is read as written last.
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return p, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(doc.Content) > 0 {
		if m, ok := decodeLast(doc.Content[0]).(map[string]any); ok {
			p.written = m
		}
	}
	p.routes, err = router.Load(p.routerPath)
	if err != nil {
		return p, err
	}
	return p, nil
}

// decodeLast is n as plain values, the last of a duplicated key winning, as
// config.Load reads it.
func decodeLast(n *yaml.Node) any {
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	if n.Kind != yaml.MappingNode {
		var v any
		_ = n.Decode(&v)
		return v
	}
	m := map[string]any{}
	for i := 0; i+1 < len(n.Content); i += 2 {
		m[n.Content[i].Value] = decodeLast(n.Content[i+1])
	}
	return m
}

func (p target) lookup(path ...string) (any, bool) {
	var v any = p.written
	for _, k := range path {
		m, ok := v.(map[string]any)
		if !ok {
			return nil, false
		}
		if v, ok = m[k]; !ok {
			return nil, false
		}
	}
	return v, true
}

// planRoutes is the routes to add, and the small route's key.
func planRoutes(rep *Report, req Request, want plan, p target) (map[string]model.RouteEntry, string, error) {
	add := map[string]model.RouteEntry{}

	// The planner and closer: a claude or codex route that takes any task.
	has := slices.ContainsFunc(router.DefaultHandover(p.routes), func(k string) bool {
		return !p.routes[k].SmallTasks()
	})
	if has && !req.New {
		rep.left("model_router.yaml planner", "a claude sonnet or codex route already takes the big tasks")
	} else {
		key, entry, err := plannerRoute(req)
		if err != nil {
			return nil, "", err
		}
		if _, taken := p.routes[key]; taken {
			rep.left("model_router.yaml "+key, "already there")
		} else {
			add[key] = entry
			rep.set("model_router.yaml "+key, "plans and closes")
		}
	}

	size := model.TaskSizeSmall
	entry := model.RouteEntry{Backend: want.executor, CLIModel: req.Exec, Tier: model.TierCheap, TaskSize: &size}
	for _, k := range p.routes.Keys() {
		e := p.routes[k]
		if e.Backend != want.executor {
			continue
		}
		if !e.SmallTasks() {
			continue
		}
		if !req.New || e.CLIModel == req.Exec {
			rep.left("model_router.yaml "+k, "the small tasks already have a route on "+string(want.executor))
			return add, k, nil
		}
	}
	parts := strings.Split(req.Exec, "/")
	name := parts[len(parts)-1]
	keys := []string{name}
	if len(parts) > 1 {
		keys = append(keys, parts[len(parts)-2]+"-"+name)
	}
	keys = append(keys, keys[len(keys)-1]+"-small")
	for _, k := range keys {
		key := string(want.executor) + "/" + k
		if _, taken := p.routes[key]; !taken {
			add[key] = entry
			rep.set("model_router.yaml "+key, "does the small tasks")
			return add, key, nil
		}
	}
	return nil, "", fmt.Errorf("every route key for %s is taken: add the route by hand", req.Exec)
}

// plannerRoute is orch's own claude/sonnet, or without claude a packaged
// standard codex route its CLI lists.
func plannerRoute(req Request) (string, model.RouteEntry, error) {
	packaged, err := scaffold.PackagedRouter()
	if err != nil {
		return "", model.RouteEntry{}, err
	}
	if req.Installed(model.BackendClaude) {
		const key = "claude/sonnet"
		e, ok := packaged[key]
		if !ok {
			return "", e, errors.New("the packaged router has no " + key)
		}
		return key, e, nil
	}
	packaged, _ = req.Lists.Available(packaged)
	for _, k := range packaged.Keys() {
		if e := packaged[k]; e.Backend == model.BackendCodex && e.Tier == model.TierStandard {
			// What it points at may be a route this project lacks.
			e.EscalationModel, e.Failover = nil, nil
			return k, e, nil
		}
	}
	return "", model.RouteEntry{}, errors.New("codex lists none of orch's standard models: add a route for it by hand")
}

// appendRoutes is the router's text with add, checked to load; nil for none.
func appendRoutes(path string, add map[string]model.RouteEntry) ([]byte, error) {
	if len(add) == 0 {
		return nil, nil
	}
	body, err := os.ReadFile(path) // #nosec G304 -- the project's own router
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	routes, err := yaml.Marshal(add)
	if err != nil {
		return nil, fmt.Errorf("encode the routes: %w", err)
	}
	var lines []string
	for _, line := range strings.Split(strings.TrimRight(string(body), "\n"), "\n") {
		// `{}` is a whole document: nothing can follow it.
		if strings.TrimSpace(line) != "{}" {
			lines = append(lines, line)
		}
	}
	out := []byte(strings.Join(lines, "\n") + "\n\n# Added by an orch recipe.\n" + string(routes))
	if _, err := router.Parse(path, out); err != nil {
		return nil, fmt.Errorf("the routes were not added: %w", err)
	}
	return out, nil
}

// planConfig is the config keys to set.
func planConfig(rep *Report, req Request, want plan, provider, review string, p target) map[string]string {
	values := map[string]string{}
	set := func(key, value, note string) {
		if now, ok := p.lookup(strings.Split(key, ".")...); ok && fmt.Sprint(now) == value {
			rep.left(key, "already "+value)
			return
		}
		values[key] = value
		rep.set(key, note)
	}

	reviewKeys := [][2]string{{"verify.reviewer", want.reviewer}, {"verify.review_model", review}, {"verify.ocr_provider", provider}}
	if current := p.config.Verify.Reviewer; req.New || current == "" {
		for _, kv := range reviewKeys {
			note := ""
			if kv[0] == "verify.reviewer" {
				note = ocrNote
			}
			set(kv[0], kv[1], note)
		}
	} else {
		why := "verify.reviewer is " + current + ": OCR will not run"
		if current == want.reviewer {
			why = "verify.reviewer is already " + current + ": the review's settings stay"
		}
		for _, kv := range reviewKeys {
			rep.left(kv[0], why)
		}
	}
	for _, off := range []struct {
		key string
		on  bool
	}{{"verify.enabled", p.config.Verify.Enabled}, {"verify.review", p.config.Verify.Review}} {
		if !off.on {
			rep.left(off.key, off.key+" is false: OCR will not run")
		}
	}

	per := "concurrency.per_provider." + string(want.executor)
	now, written := p.lookup("concurrency", "per_provider", string(want.executor))
	// 2 and 3 are what orch's default and templates write.
	if req.New || !written || now == 2 || now == 3 {
		set(per, strconv.Itoa(want.perProvider), "")
	} else {
		rep.left(per, fmt.Sprintf("it is %v", now))
	}

	branch := req.BaseBranch()
	if !req.New {
		rep.left("vcs.provider", "to have tasks land on a local branch, set by hand: vcs.provider: "+config.VCSProviderLocal)
		rep.left("dispatch.base_branch", "to have tasks land on a local branch: git branch "+branch+
			", then set by hand: dispatch.base_branch: "+branch)
		return values
	}
	set("vcs.provider", config.VCSProviderLocal, "")
	set("dispatch.base_branch", branch, "")
	// The branch the work started from. On the work branch itself there is
	// nothing to tell, and origin's default stands.
	if from := currentBranch(p.root); from != "" && from != branch {
		set("vcs.pr_base", from, "")
	}
	return values
}

// budgetEdit is what planBudgets found to do; write is nil for nothing.
type budgetEdit struct {
	write  func() error
	raised bool // a preset's cap goes up
}

// planBudgets raises or removes the executor's entry, each preset on its own:
// on an existing project only where it still holds the packaged one.
func planBudgets(rep *Report, req Request, want plan, path string) (budgetEdit, error) {
	var out budgetEdit
	name := string(want.executor)
	if _, err := os.Stat(path); err != nil {
		rep.left("budgets.yaml "+name, "there is no budgets.yaml: nothing caps "+name)
		return out, nil
	}
	packaged, err := packagedBudgets()
	if err != nil {
		return out, err
	}
	var presets []string
	changed := false
	change := func(rep *Report, root *yaml.Node) error {
		all := child(root, "presets")
		if all == nil || all.Kind != yaml.MappingNode {
			return fmt.Errorf("%s has no presets", path)
		}
		for i := 0; i+1 < len(all.Content); i += 2 {
			preset, entries := all.Content[i].Value, all.Content[i+1]
			presets = append(presets, preset)
			key := "budgets.yaml " + preset + "." + name
			entry := child(entries, name)
			if entry == nil {
				rep.left(key, "no entry: no cap")
				continue
			}
			tokens := child(entry, "token_budget")
			if !want.uncap && tokens != nil && tokens.Value == strconv.Itoa(want.cap) {
				rep.left(key, fmt.Sprintf("already %d tokens a day", want.cap))
				continue
			}
			if !req.New && !reflect.DeepEqual(decodeLast(entry), packaged[preset][name]) {
				rep.left(key, "edited: this cap still applies")
				continue
			}
			if want.uncap {
				changed = true
				remove(entries, name)
				rep.set(key, "removed: your server has no token cap")
				continue
			}
			if tokens == nil || entry.Kind != yaml.MappingNode {
				return fmt.Errorf("%s: %s has no token_budget", path, key)
			}
			if was, err := strconv.Atoi(tokens.Value); err != nil || was < want.cap {
				out.raised = true
			}
			changed = true
			tokens.Tag, tokens.Value = "!!int", strconv.Itoa(want.cap)
			rep.set(key, fmt.Sprintf("%d tokens a day", want.cap))
		}
		return nil
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- the project's own budgets
	if err != nil {
		return out, fmt.Errorf("read %s: %w", path, err)
	}
	var doc yaml.Node
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return out, fmt.Errorf("parse %s: %w", path, err)
	}
	if len(doc.Content) == 0 {
		return out, nil
	}
	if err := change(rep, doc.Content[0]); err != nil {
		return out, err
	}
	// Nothing to change leaves the file as it is, byte for byte.
	if !changed {
		return out, nil
	}
	for _, preset := range presets {
		if _, err := budget.LoadConfig(path, preset); err != nil {
			return out, err
		}
	}
	out.write = func() error {
		presets = nil
		return config.EditYAML(path, func(root *yaml.Node) error { return change(&Report{}, root) }, func(written string) error {
			for _, preset := range presets {
				if _, err := budget.LoadConfig(written, preset); err != nil {
					return err
				}
			}
			return nil
		})
	}
	return out, nil
}

// packagedBudgets is the packaged budgets.yaml's presets.
func packagedBudgets() (map[string]map[string]any, error) {
	raw, err := scaffold.PackagedBudgets()
	if err != nil {
		return nil, err
	}
	var doc struct {
		Presets map[string]map[string]any `yaml:"presets"`
	}
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("parse the packaged budgets.yaml: %w", err)
	}
	return doc.Presets, nil
}

// child is the value of key in the mapping m, nil without one.
func child(m *yaml.Node, key string) *yaml.Node {
	if m.Kind == yaml.AliasNode {
		m = m.Alias
	}
	if m.Kind != yaml.MappingNode {
		return nil
	}
	for i := len(m.Content) - 2; i >= 0; i -= 2 {
		if m.Content[i].Value == key {
			return m.Content[i+1]
		}
	}
	return nil
}

// remove drops key from the mapping m, keeping the comments it had.
func remove(m *yaml.Node, key string) {
	for i := len(m.Content) - 2; i >= 0; i -= 2 {
		if m.Content[i].Value != key {
			continue
		}
		kept := comments(m.Content[i], m.Content[i+1])
		m.Content = append(m.Content[:i], m.Content[i+2:]...)
		switch {
		case kept == "":
		case i < len(m.Content): // above the next entry
			m.Content[i].HeadComment = joinComments(kept, m.Content[i].HeadComment)
		case i > 0: // below the one before
			m.Content[i-2].FootComment = joinComments(m.Content[i-2].FootComment, kept)
		default:
			m.HeadComment = joinComments(m.HeadComment, kept)
		}
	}
}

// comments are those of the nodes and of everything in them.
func comments(nodes ...*yaml.Node) string {
	out := ""
	for _, n := range nodes {
		out = joinComments(out, n.HeadComment, n.LineComment, comments(n.Content...), n.FootComment)
	}
	return out
}

func joinComments(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), "\n")
}

// moveSample puts init's sample task, if it is all there is, on the small route.
func moveSample(rep *Report, path, route string) error {
	tf, err := model.LoadTasksFile(path)
	if err != nil {
		return err
	}
	if !scaffold.OnlySampleTask(tf.Tasks) || tf.Tasks[0].Model == route {
		return nil
	}
	tf.Tasks[0].Model = route
	if err := model.SaveTasksFile(path, tf); err != nil {
		return err
	}
	rep.set("tasks.json "+tf.Tasks[0].ID, "runs on "+route)
	return nil
}
