package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/atomize"
	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/skills"
)

// The contract tests for the embedded skills live here rather than in
// internal/skills because they check skills against the rest of the binary —
// the command tree, the atomize parser, the default router — and
// internal/skills is a leaf that imports none of it.

// G6.5 names six skills; orch-tdd and orch-e2e came after. List walks whatever
// the embed matched, so a missing directory would not fail anything else: it
// would just install one skill fewer, silently.
func TestTheSkillsAreEmbedded(t *testing.T) {
	all, err := skills.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, s := range all {
		got = append(got, s.Name)
	}
	want := []string{"orch", "orch-arch", "orch-discover", "orch-e2e", "orch-plan", "orch-prd", "orch-spec", "orch-tasks", "orch-tdd"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("embedded skills = %v, want %v", got, want)
	}
}

// Claude Code finds a skill by its frontmatter `name`, and Cursor's rule file
// is built from `description` read as one line. A name that drifts from its
// directory installs under one name and answers to another.
func TestEverySkillHasAMatchingNameAndAOneLineDescription(t *testing.T) {
	all, err := skills.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		fm, ok := frontmatterBlock(s.Content)
		if !ok {
			t.Errorf("%s: no frontmatter block", s.Name)
			continue
		}
		fields := map[string]string{}
		for _, line := range strings.Split(fm, "\n") {
			if k, v, found := strings.Cut(line, ":"); found && !strings.HasPrefix(line, " ") {
				fields[k] = strings.TrimSpace(v)
			}
		}
		if fields["name"] != s.Name {
			t.Errorf("%s: frontmatter name = %q, want the directory name", s.Name, fields["name"])
		}
		if len(fields["description"]) < 60 {
			t.Errorf("%s: description %q is too short to tell an agent when to load the skill", s.Name, fields["description"])
		}
		if len(fields) != 2 {
			t.Errorf("%s: frontmatter keys = %v, want exactly name and description (the only two the installer reads)", s.Name, fields)
		}
	}
}

// "Sin rutas absolutas": a skill is installed on machines that are not the one
// it was written on. Paths an agent should use are project-relative; the one
// home-relative path a skill may name is where an installer writes.
func TestNoSkillNamesAMachineSpecificPath(t *testing.T) {
	personal := regexp.MustCompile(`/home/|/Users/|/mnt/|/tmp/|/var/folders/|[A-Z]:\\`)
	all, err := skills.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range all {
		for i, line := range strings.Split(s.Content, "\n") {
			if personal.MatchString(line) {
				t.Errorf("%s:%d: machine-specific path: %s", s.Name, i+1, strings.TrimSpace(line))
			}
		}
	}
}

// orch-spec's example is the format an agent copies. It has to be exactly
// what the real parser reads, or every spec written from it loses tasks
// without a word: the parser drops what it does not match.
func TestTheOrchSpecExampleAtomizesCleanly(t *testing.T) {
	s, ok := skills.Get("orch-spec")
	if !ok {
		t.Fatal("orch-spec is not embedded")
	}
	example, ok := fencedBlock(s.Content, "markdown")
	if !ok {
		t.Fatal("orch-spec has no ```markdown example")
	}

	// Zero warnings covers the frontmatter too: a type other than spec, a
	// project_id other than the active project's, or a phase header that
	// disagrees with `phase:` each surface here and nowhere else.
	res := atomize.ParseText(example, filepath.Join("specs", "f1-auth.md"), "specs", "sample-project")
	if len(res.Warnings) != 0 {
		t.Errorf("the example produces parser warnings: %v", res.Warnings)
	}

	type want struct {
		model string
		hours float64
		deps  []string
		files int
	}
	wantTasks := map[string]want{
		"F1.1.T1": {"claude/sonnet", 3, nil, 5},
		"F1.2.T1": {"claude/sonnet", 2, []string{"F1.1.T1"}, 2},
		"F1.3.T1": {"claude/sonnet", 4, []string{"F1.1.T1"}, 3},
	}
	if len(res.Tasks) != len(wantTasks) {
		t.Fatalf("parsed %d tasks, want %d: %+v", len(res.Tasks), len(wantTasks), res.Tasks)
	}
	for _, task := range res.Tasks {
		w, ok := wantTasks[task.ID]
		if !ok {
			t.Errorf("unexpected task %s", task.ID)
			continue
		}
		if task.Model != w.model || task.EstimateHours != w.hours || len(task.Files) != w.files ||
			!reflect.DeepEqual(nilIfEmpty(task.Dependencies), w.deps) {
			t.Errorf("%s = model %q, %gh, deps %v, %d files; want %q, %gh, %v, %d files",
				task.ID, task.Model, task.EstimateHours, task.Dependencies, len(task.Files),
				w.model, w.hours, w.deps, w.files)
		}
		if task.Phase != 1 {
			t.Errorf("%s phase = %d, want 1", task.ID, task.Phase)
		}
		// The skill tells agents a Done-when line belongs in the description,
		// not as a field; check the parser agrees.
		if !strings.Contains(task.Description, "Done when:") {
			t.Errorf("%s: description lost its Done-when line: %q", task.ID, task.Description)
		}
		if task.SpecRef != "f1-auth.md#"+task.ID {
			t.Errorf("%s specRef = %q", task.ID, task.SpecRef)
		}
	}

	// The two tasks after the skeleton run at the same time, so the example
	// must keep the rule it teaches: they never share a file.
	owner := map[string]string{}
	for _, task := range res.Tasks {
		if task.ID == "F1.1.T1" {
			continue
		}
		for _, f := range task.Files {
			if other, ok := owner[f]; ok {
				t.Errorf("%s and %s run in parallel and both write %s", other, task.ID, f)
			}
			owner[f] = task.ID
		}
	}

	// A model the default router does not route would make the example the
	// first thing `orch router validate` rejects in a templated project.
	rtr, err := router.Load(filepath.Join("..", "scaffold", "defaults", "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	keys := map[string]bool{}
	for _, k := range rtr.Keys() {
		keys[k] = true
	}
	for id, w := range wantTasks {
		if !keys[w.model] {
			t.Errorf("%s: model %q has no route in the default model_router.yaml", id, w.model)
		}
	}
}

// orch-prd and orch-arch write `type: prd` / `type: arch`. Atomize knows both,
// and a typo there would be reported as an invalid type on every atomize run
// that walks past the file.
func TestPRDAndArchFrontmatterTypesAreOnesAtomizeKnows(t *testing.T) {
	for name, typ := range map[string]string{"orch-prd": "prd", "orch-arch": "arch"} {
		s, ok := skills.Get(name)
		if !ok {
			t.Fatalf("%s is not embedded", name)
		}
		block, ok := fencedBlock(s.Content, "yaml")
		if !ok {
			t.Fatalf("%s has no ```yaml frontmatter example", name)
		}
		// Parsing the frontmatter is the only way to see how atomize reads
		// it: a known-but-not-consumed type (what prd and arch are) yields
		// exactly one warning naming that type. An unknown type says
		// "no es válido" instead, and a YAML error — the placeholder text
		// in these examples is where one would come from — says
		// "malformado" and drops the type entirely.
		res := atomize.ParseText(block, name+".md", ".", "")
		wantWarning := "type='" + typ + "' no es un tipo consumible"
		if len(res.Warnings) != 1 || !strings.Contains(res.Warnings[0], wantWarning) {
			t.Errorf("%s: warnings = %v, want exactly one containing %q", name, res.Warnings, wantWarning)
		}
		if len(res.Tasks) != 0 {
			t.Errorf("%s: frontmatter example parsed into %d tasks", name, len(res.Tasks))
		}
	}
}

func frontmatterBlock(content string) (string, bool) {
	if !strings.HasPrefix(content, "---\n") {
		return "", false
	}
	end := strings.Index(content[4:], "\n---")
	if end == -1 {
		return "", false
	}
	return content[4 : 4+end], true
}

// fencedBlock returns the body of the first ```lang fence in content.
func fencedBlock(content, lang string) (string, bool) {
	open := "```" + lang + "\n"
	start := strings.Index(content, open)
	if start == -1 {
		return "", false
	}
	body := content[start+len(open):]
	end := strings.Index(body, "\n```")
	if end == -1 {
		return "", false
	}
	return body[:end+1], true
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}

// TestEmbeddedSkillsOnlyNameCommandsThatExist is the check a skill needs and
// no reader of one does: every `orch ...` invocation an embedded SKILL.md
// shows an agent must resolve against this binary's real command tree —
// subcommand by subcommand, flag by flag — and must not lean on a flag whose
// own help says it is not implemented. A skill is the one document an agent
// follows literally, so a stale verb (`orch stop`) or a flag that only prints
// an error (`task set --model`) there costs a failed step on every run, and
// nothing else in the tree would notice it.
//
// Only code is checked, never prose: inline code spans that start with
// `orch `, and lines of fenced blocks that do. "orch dispatches ready tasks"
// in a sentence is not an invocation.
func TestEmbeddedSkillsOnlyNameCommandsThatExist(t *testing.T) {
	all, err := skills.List()
	if err != nil {
		t.Fatal(err)
	}
	if len(all) == 0 {
		t.Fatal("no embedded skills: the check below would pass over nothing")
	}
	root, _ := newRootCmd("test")

	checked := 0
	for _, s := range all {
		for _, inv := range orchInvocations(s.Content) {
			checked++
			if problem := resolveInvocation(root, inv); problem != "" {
				t.Errorf("%s: `%s`: %s", s.Name, inv, problem)
			}
		}
	}
	// A regression in orchInvocations that finds nothing would turn this into
	// a test of nothing; the skills carry far more than this.
	if checked < 30 {
		t.Errorf("found only %d orch invocations across %d skills — is the extractor broken?", checked, len(all))
	}
}

var inlineCode = regexp.MustCompile("`([^`\n]+)`")

// orchInvocations returns every command line in content that invokes orch:
// fenced lines starting with "orch ", and inline code spans that do.
func orchInvocations(content string) []string {
	var out []string
	inFence := false
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			if strings.HasPrefix(trimmed, "orch ") {
				out = append(out, trimmed)
			}
			continue
		}
		for _, m := range inlineCode.FindAllStringSubmatch(line, -1) {
			if strings.HasPrefix(m[1], "orch ") {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// resolveInvocation walks inv ("orch verb sub --flag value ...") down root and
// reports the first thing that does not exist, or "" when all of it does.
// Subcommands are only matched until the first flag or positional argument,
// the way cobra itself parses; a `#` comment, a pipe or a shell operator ends
// the command.
func resolveInvocation(root *cobra.Command, inv string) string {
	fields := strings.Fields(inv)[1:] // drop "orch"
	cmd := root
	descending := true
	for _, tok := range fields {
		if tok == "#" || strings.HasPrefix(tok, "#") || tok == "|" || tok == "&&" || tok == ";" {
			break
		}
		if strings.HasPrefix(tok, "-") {
			descending = false
			name := strings.TrimLeft(strings.SplitN(tok, "=", 2)[0], "-")
			var f = cmd.Flags().Lookup(name)
			if f == nil {
				f = cmd.InheritedFlags().Lookup(name)
			}
			if f == nil {
				// The root's own persistent flags (--project-root) are not in
				// its Flags() until cobra merges them at Execute time.
				f = cmd.PersistentFlags().Lookup(name)
			}
			if f == nil && !strings.HasPrefix(tok, "--") && len(name) == 1 {
				f = cmd.Flags().ShorthandLookup(name)
			}
			// cobra only registers --help everywhere and --version on a root
			// with a Version at Execute time, so neither is in the tree yet.
			if f == nil && (name == "help" || name == "h" || (cmd == root && name == "version" && root.Version != "")) {
				continue
			}
			if f == nil {
				return "`" + cmd.CommandPath() + "` has no flag " + tok
			}
			if strings.Contains(f.Usage, "not implemented") {
				return "`" + cmd.CommandPath() + " " + tok + "` is not implemented: " + f.Usage
			}
			continue
		}
		if !descending {
			continue // a flag value or a positional argument
		}
		if strings.HasPrefix(tok, "<") {
			break // `orch <verb> --help`: a placeholder names no command to check
		}
		if sub := findSub(cmd, tok); sub != nil {
			cmd = sub
			continue
		}
		if cmd == root {
			return "no such command " + tok
		}
		descending = false // the first positional argument
	}
	return ""
}

func findSub(cmd *cobra.Command, name string) *cobra.Command {
	for _, c := range cmd.Commands() {
		if c.Name() == name || c.HasAlias(name) {
			return c
		}
	}
	return nil
}

// The E2E task orch-spec tells a phase with screens to end with goes through
// the real parser too: with a phase header of its own, its one task parses
// with its dependencies and both files, and nothing warns.
func TestTheOrchSpecE2ETaskAtomizesCleanly(t *testing.T) {
	s, ok := skills.Get("orch-spec")
	if !ok {
		t.Fatal("orch-spec is not embedded")
	}
	_, rest, ok := strings.Cut(s.Content, "## End-to-end tests for a phase with screens")
	if !ok {
		t.Fatal("orch-spec lost its E2E section")
	}
	example, ok := fencedBlock(rest, "markdown")
	if !ok {
		t.Fatal("the E2E section has no ```markdown example")
	}
	spec := "---\ntype: spec\nproject_id: sample-project\nphase: 2\n---\n\n# F2 — Checkout\n\n" + example
	res := atomize.ParseText(spec, filepath.Join("specs", "f2-checkout.md"), "specs", "sample-project")
	if len(res.Warnings) != 0 {
		t.Errorf("the E2E example produces parser warnings: %v", res.Warnings)
	}
	if len(res.Tasks) != 1 {
		t.Fatalf("parsed %d tasks, want the one E2E task: %+v", len(res.Tasks), res.Tasks)
	}
	task := res.Tasks[0]
	if task.ID != "F2.9.T1" || !reflect.DeepEqual(task.Dependencies, []string{"F2.2.T1", "F2.3.T1"}) || len(task.Files) != 2 ||
		!strings.Contains(task.Description, "Done when:") || !strings.Contains(task.Description, "orch-e2e") {
		t.Errorf("E2E task = %+v", task)
	}
}

// The small task orch-spec shows (F28) comes right after the format example. It
// is what a planner copies for a small route, so it has to parse whole and draw
// no advice on one.
func TestTheOrchSpecSmallExampleFitsASmallRoute(t *testing.T) {
	s, ok := skills.Get("orch-spec")
	if !ok {
		t.Fatal("orch-spec is not embedded")
	}
	_, rest, _ := strings.Cut(s.Content, "```markdown\n") // the format example
	rest, _, _ = strings.Cut(rest, "## End-to-end tests for a phase with screens")
	example, ok := fencedBlock(rest, "markdown")
	if !ok {
		t.Fatal("orch-spec has no second ```markdown example, for a small task")
	}
	res := atomize.ParseText(example, filepath.Join("specs", "f3-prices.md"), "specs", "sample-project")
	if len(res.Warnings) != 0 {
		t.Errorf("the small example produces parser warnings: %v", res.Warnings)
	}
	if len(res.Tasks) != 1 {
		t.Fatalf("parsed %d tasks, want one: %+v", len(res.Tasks), res.Tasks)
	}
	p := res.Tasks[0]
	task := model.Task{ID: p.ID, Model: p.Model, Files: p.Files, EstimateHours: p.EstimateHours}
	small := func(m string) bool { return m == "pi/local-small" }
	if !small(task.Model) || len(task.Files) != 2 {
		t.Errorf("small example = model %q, files %v; want pi/local-small and two files", task.Model, task.Files)
	}
	if advice := graph.Advise([]model.Task{task}, small); len(advice) != 0 {
		t.Errorf("the small example draws advice on a small route: %+v", advice)
	}
	for _, want := range []string{"Done when:", "Verify:"} {
		if !strings.Contains(p.Description, want) {
			t.Errorf("small example's description has no %q line: %q", want, p.Description)
		}
	}
}

// What orch-spec says about a small route has to be what orch does (F28): the
// field and the limits `orch validate` advises on. The steps and the rows are
// compared whole, because a rule that is reversed or gone still leaves the text
// around it.
func TestOrchSpecSizesATaskByItsRoute(t *testing.T) {
	s, ok := skills.Get("orch-spec")
	if !ok {
		t.Fatal("orch-spec is not embedded")
	}
	_, rest, ok := strings.Cut(s.Content, "### Order of decision")
	if !ok {
		t.Fatal("orch-spec has no order of decision")
	}
	order, rest, ok := strings.Cut(rest, "### Two layers")
	if !ok {
		t.Fatal("orch-spec has no two layers after the order of decision")
	}
	wantOrder := strings.Join([]string{
		"1. Separate the work by behaviour, and look at how hard each part is.",
		"2. Give design, integration and security, and the files that join the slice (shared types, router, registry, entry point), to a Claude or Codex route without `task_size`. Filling a stub in a file the skeleton left does not make that file shared.",
		"Pick the cheapest model that gets it right (`tier: premium` for design or security; a tier is a price, not a size) and say why in `Reason`.",
		"3. Give the mechanical, well-defined work to a route with `task_size: small`, when `.orchestrator/model_router.yaml` has one. If it cannot be cut into pieces that each pass their own `Verify` within a small task's limits, give it whole to a route without `task_size`.",
		"4. Size each task by its route: a small route takes small tasks, a route without the field takes normal ones. Never guess from the model's name, its price, its `tier` or whether its weights are open.",
		"5. `orch-tasks` applies the spec and runs `orch validate`: split here each task it calls too big.",
	}, " ")
	// Where a line wraps is not part of a rule.
	if got := oneLine(order); got != wantOrder {
		t.Errorf("order of decision =\n%s\nwant\n%s", got, wantOrder)
	}

	var rows []string
	for _, line := range strings.Split(rest, "\n") {
		if strings.HasPrefix(line, "|") {
			rows = append(rows, oneLine(line))
		}
	}
	wantRows := []string{
		"| | Every task | Small route | Any other route |",
		"|---|---|---|---|",
		"| Verification | one `Verify:` command in the description; with nothing to test, say so | the same | the same |",
		"| End | when it passes, finish: no more tests | the same | the same |",
		"| Signatures, paths, an example to imitate | present | complete | only what it cannot find itself |",
		"| Of the spec, what the agent reads | its section first | only its section | more if it needs it |",
		fmt.Sprintf("| Files to write | exact paths | up to %d, tests included | no new limit |", graph.SmallMaxFiles),
		"| Reading in all | — | about 15,000 tokens | no new limit |",
		fmt.Sprintf("| Estimate | never empty | 0.5–%d h | 1–4 h, never above 8 h |", graph.SmallMaxHours),
	}
	if !reflect.DeepEqual(rows, wantRows) {
		t.Errorf("table =\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(wantRows, "\n"))
	}

	for _, want := range []string{"Normal tasks do not shrink", `no "as above"`} {
		if !strings.Contains(oneLine(s.Content), want) {
			t.Errorf("orch-spec does not say %q", want)
		}
	}
}

// The limits of a small task (F28) are copied by hand into the docs and the
// skill, each in its language's way of writing a thousand. The table of
// orch-spec has its own test above.
func TestTheDocsSayTheSmallTaskLimitsOrchHas(t *testing.T) {
	files, hours := graph.SmallMaxFiles, graph.SmallMaxHours
	thousands := func(n int, sep string) string { return fmt.Sprintf("%d%s%03d", n/1000, sep, n%1000) }
	section, whole := thousands(prompt.DescriptionMax, ","), thousands(prompt.PromptMax, ",")
	dotted := thousands(prompt.DescriptionMax, ".")

	for path, wants := range map[string][]string{
		"internal/skills/orch-spec/SKILL.md": {"keep the section under " + section + " characters"},
		"docs/CONFIG.md":                     {"whole, up to " + section + " characters", "over its limit of " + whole},
		"docs/CLI.md": {
			fmt.Sprintf("`size.files` (more than %d files)", files),
			fmt.Sprintf("`size.estimate` (over %d h)", hours),
		},
		"docs/PREFLIGHT.md": {
			fmt.Sprintf("names more than %d files", files),
			fmt.Sprintf("the estimate is over %d h", hours),
		},
		"docs/MANUAL.en.md": {
			fmt.Sprintf("more than %d files or estimates over %d h", files, hours),
			"up to " + section + " characters",
		},
		"docs/MANUAL.es.md": {
			fmt.Sprintf("más de %d archivos o tiene una estimación de más de %d h", files, hours),
			"hasta " + dotted + " caracteres",
		},
		"docs/MANUAL.pt.md": {
			fmt.Sprintf("mais de %d arquivos ou tem estimativa acima de %d h", files, hours),
			"até " + dotted + " caracteres",
		},
	} {
		data, err := os.ReadFile(filepath.Join("..", "..", path))
		if err != nil {
			t.Fatal(err)
		}
		// Where a line wraps is not part of the sentence.
		text := oneLine(string(data))
		for _, want := range wants {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %q", path, want)
			}
		}
	}
}

// The examples are what a planner copies, so each of their tasks carries the
// `Verify:` command the rules ask for.
func TestEveryOrchSpecExampleTaskHasItsVerifyCommand(t *testing.T) {
	s, ok := skills.Get("orch-spec")
	if !ok {
		t.Fatal("orch-spec is not embedded")
	}
	want := map[string]string{
		"F1.1.T1": "pnpm vitest run src/api/session.test.ts",
		"F1.2.T1": "pnpm vitest run src/auth/types.test.ts",
		"F1.3.T1": "pnpm vitest run src/api/session.test.ts",
		"F3.1.T1": "pnpm vitest run src/format/price.test.ts",
		"F2.9.T1": "pnpm playwright test tests/e2e/checkout.spec.ts",
	}
	rest, found := s.Content, 0
	for {
		example, ok := fencedBlock(rest, "markdown")
		if !ok {
			break
		}
		_, rest, _ = strings.Cut(rest, "```markdown\n"+example)
		for _, task := range atomize.ParseText(example, "example.md", ".", "").Tasks {
			found++
			line := "\n\nVerify: `" + want[task.ID] + "`. When it passes, finish; add no"
			if !strings.Contains(task.Description, line) || !strings.HasSuffix(oneLine(task.Description), "add no more tests.") {
				t.Errorf("%s: description does not end with its Verify paragraph:\n%s", task.ID, task.Description)
			}
		}
	}
	if found != len(want) {
		t.Errorf("found %d example tasks, want %d", found, len(want))
	}
}

// Advice leaves `orch validate` at exit 0, so orch-tasks has to say to read it,
// and how to shorten the files of a task that atomize will not touch.
func TestOrchTasksSaysHowToFixAdvice(t *testing.T) {
	s, ok := skills.Get("orch-tasks")
	if !ok {
		t.Fatal("orch-tasks is not embedded")
	}
	for _, want := range []string{"still exit 0", "shorten its list too", "orch task edit --id F1.1.T1 --files"} {
		if !strings.Contains(oneLine(s.Content), want) {
			t.Errorf("orch-tasks does not say %q", want)
		}
	}
}

// oneLine is s with every run of spaces and newlines as one space.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// The two places where following the supervision loop word by word would say
// all went well when it did not: a run that refused to start leaves the one
// before it to be read, and handling an item of an ended run resumes nothing.
func TestOrchSkillSupervisionDoesNotReportAnotherRunAsDone(t *testing.T) {
	s, ok := skills.Get("orch")
	if !ok {
		t.Fatal("orch is not embedded")
	}
	text := oneLine(s.Content)
	for _, want := range []string{
		"If it is not your run, do not act on the exit code:",
		"if `run.status` is `ended`, start `orch run` again, then call `orch wait`",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the orch skill no longer says %q", want)
		}
	}
}

// What the two planning skills say about closing tasks and smoke tests (F30).
// Sentences are compared whole: a rule that is reversed still keeps its words.
func TestTheSkillsHoldTheClosingAndSmokeRules(t *testing.T) {
	for name, wants := range map[string][]string{
		"orch-spec": {
			"## Closing tasks",
			"Only when `.orchestrator/model_router.yaml` has a route with `task_size: small`, or `.orchestrator/config.yaml` has a `verify.e2e_smoke` command; with neither, plan as if this section were not here.",
			"End every package with a closing task: it depends, directly or through others, on every other task of its package.",
			"The last one of a phase depends on every other task of the phase too.",
			"Give it a Claude Sonnet or Codex route without `task_size`, also when it is the only task of its package.",
			"to put the package's pieces together, to write an integration test of its own, to review the package's changes, to end its done note with a line starting `Verdict:` and to block its task when it would not accept them.",
			"Only with `verify.e2e_smoke` does it write smoke tests too, and `orch validate` check its dependencies and route.",
		},
		"orch-e2e": {
			"In a project with `verify.e2e_smoke`, tag 1 to 3 tests per package `@smoke`",
			"Never edit, skip or `fixme` a test to make a failed check pass.",
			"When a test looks wrong, block your task and say why.",
			"`test.fixme()` is only for a new test of a defect this task may not fix: give the reason in it and name it in your done note.",
		},
	} {
		s, ok := skills.Get(name)
		if !ok {
			t.Fatalf("%s is not embedded", name)
		}
		for _, want := range wants {
			if !strings.Contains(oneLine(s.Content), want) {
				t.Errorf("%s does not say %q", name, want)
			}
		}
	}
}
