package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/skills"
)

// startFirstRun is how many tasks `orch start` offers to run: enough to see
// agents work side by side, few enough to spend little.
const startFirstRun = 2

// planFromRepo is what the planner is asked to plan when `orch start` gets no idea.
const planFromRepo = "plan the next work for this repository from its README and its open GitHub issues (gh issue list)"

// newStartCmd is `orch start` (#377): from one sentence to agents working.
// claude or codex plans (the embedded orch-plan skills, in the user's own
// session of it); orch checks what it wrote, estimates it and runs the first
// tasks.
func newStartCmd(flags *projectFlags) *cobra.Command {
	var yes, noRun, replan, noPerms bool
	cmd := &cobra.Command{
		Use:   `start ["what you want to build"]`,
		Short: "From an idea to agents working: scaffold, plan with claude or codex, check, estimate, run",
		Long: "Scaffold an orch project here if there is none (no questions; models from the\n" +
			"CLIs on PATH), install the planning skills, and hand the terminal to the planner\n" +
			"with orch-plan <idea> — with no idea, it plans from the README and open issues.\n" +
			"The planner is the CLI of the project's premium default model when that is claude\n" +
			"or codex, else claude, else codex; with neither on PATH, start stops before\n" +
			"writing anything. When the planner exits, orch re-routes tasks whose CLI is not\n" +
			"installed, validates the\n" +
			"plan, prints its estimate and offers to run the first " + strconv.Itoa(startFirstRun) + " tasks with the\n" +
			"dashboard open. A project that already has tasks skips planning unless --replan.",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			idea := ""
			if len(args) == 1 {
				idea = strings.TrimSpace(args[0])
			}
			return runStart(cmd, flags, idea, yes, noRun, replan, noPerms)
		},
	}
	cmd.Flags().BoolVarP(&yes, "yes", "y", false, "Do not ask: allow orch's agent rules and run the first tasks")
	cmd.Flags().BoolVar(&noPerms, "no-permissions", false,
		"Do not allow orch's agent rules in the settings of the CLIs the plan uses; orch claude-permissions / orch agy-permissions add them later")
	cmd.Flags().BoolVar(&noRun, "no-run", false, "Stop after the estimate; run nothing")
	cmd.Flags().BoolVar(&replan, "replan", false, "Plan again even though tasks.json has tasks")
	return cmd
}

func runStart(cmd *cobra.Command, flags *projectFlags, idea string, yes, noRun, replan, noPerms bool) error {
	out := cmd.OutOrStdout()
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	term := scaffold.NewWizardIO(cmd.InOrStdin(), out)
	ask := term.Confirm
	if yes {
		ask = nil
	}

	root := flags.root
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return fmt.Errorf("resolving the current directory: %w", err)
		}
		root = cwd
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return fmt.Errorf("resolving %s: %w", root, err)
	}

	installed := installedCLIs()
	if len(installed) == 0 {
		return withExitCode(1, errNoCLI)
	}
	if err := exec.Command("git", "-C", root, "rev-parse", "--git-dir").Run(); err != nil { // #nosec G204 -- fixed git subcommand on the project root
		return withExitCode(1, fmt.Errorf("%s is not a git repository (%w); orch gives each task its own branch — run `git init` there first", root, err))
	}
	say("✓ %s on PATH · git repository", strings.Join(installed, ", "))

	// A project already here is used as it is; otherwise one is scaffolded
	// with every default and no question.
	_, tasksErr := os.Stat(filepath.Join(root, "tasks.json"))
	_, orchErr := os.Stat(filepath.Join(root, ".orchestrator"))
	if tasksErr != nil && orchErr != nil {
		// A new project is planned right away: with no CLI that can plan,
		// say so before anything is written.
		if _, err := pickPlanner("", router.OnPath); err != nil {
			return withExitCode(1, err)
		}
		consent := term.ConfirmOrNo
		if yes {
			consent = nil
		}
		if err := scaffoldForStart(cmd.Context(), root, consent, say); err != nil {
			return withExitCode(1, err)
		}
	}
	scoped := *flags
	scoped.root = root

	paths, err := resolveAndValidate(&scoped)
	if err != nil {
		return withExitCode(1, err)
	}
	tf, err := project.Definitions(paths.TasksJSON())
	if err != nil {
		return withExitCode(1, err)
	}

	switch {
	// A project holding only init's sample task has nothing planned yet (#376).
	case len(tf.Tasks) == 0 || scaffold.OnlySampleTask(tf.Tasks) || replan:
		pl, err := pickPlanner(premiumBackend(tf.Meta), router.OnPath)
		if err != nil {
			return withExitCode(1, err)
		}
		if err := installPlanningSkills(out, pl); err != nil {
			return withExitCode(1, err)
		}
		if idea == "" {
			idea = planFromRepo
		}
		name := string(pl.backend)
		say("→ %s plans it with %sorch-plan. Answer and correct it there; exit %s (%s) once tasks.json is written.",
			name, pl.mention, name, pl.exit)
		say("")
		plan := exec.CommandContext(cmd.Context(), name, pl.mention+"orch-plan "+idea) // #nosec G204 -- a fixed planner CLI; the user's own idea, passed as one argument
		plan.Dir = root
		plan.Stdin, plan.Stdout, plan.Stderr = cmd.InOrStdin(), out, cmd.ErrOrStderr()
		if err := plan.Run(); err != nil {
			say("! %s exited with %v", name, err)
		}
		say("")
		if tf, err = project.Definitions(paths.TasksJSON()); err != nil {
			return withExitCode(1, err)
		}
		if len(tf.Tasks) == 0 || scaffold.OnlySampleTask(tf.Tasks) {
			return withExitCode(1, fmt.Errorf("%s finished without writing tasks to tasks.json; run `orch start` again to keep planning", name))
		}
	case idea != "":
		say("tasks.json already has %d tasks: planning skipped (--replan plans again).", len(tf.Tasks))
	}

	ready, err := readyPlan(cmd.Context(), &scoped, paths, tf, ask, out, noPerms)
	if err != nil {
		return withExitCode(1, err)
	}
	if ready == 0 {
		say("No task is todo yet: promote the ones to run with `orch task-status <id> todo`, then `orch run`.")
		return nil
	}
	if noRun {
		say("Next: orch run --max-tasks %d", startFirstRun)
		return nil
	}
	if ask != nil {
		ok, err := ask(fmt.Sprintf("Run the first %d now?", startFirstRun))
		if err != nil {
			return err
		}
		if !ok {
			say("Nothing run. `orch run --max-tasks %d` when you are ready.", startFirstRun)
			return nil
		}
	}
	return runWithDashboard(cmd, root, say)
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func orBlankTier(s string) string {
	if s == "" {
		return "none installed"
	}
	return s
}

// planner is a CLI `orch start` can hand planning to: it reads the embedded
// skills from its own skills directory, and the orch-plan skill is named in
// its first prompt with mention.
type planner struct {
	backend model.Backend
	target  skills.Target
	mention string // how the CLI's prompt invokes a skill by name
	exit    string // how the operator leaves the CLI when the plan is written
}

// planners are the CLIs that run orch's planning skills, in the order start
// prefers them when the project names none: claude, whose skills orch was
// written against, then codex, which discovers skills the same way.
var planners = []planner{
	{backend: model.BackendClaude, target: skills.TargetClaude, mention: "/", exit: "/exit"},
	{backend: model.BackendCodex, target: skills.TargetCodex, mention: "$", exit: "/quit"},
}

// pickPlanner is the planner `orch start` uses: preferred (the CLI of the
// project's premium default model) when it can plan and is on PATH, else the
// first of planners on PATH. None is an error that says what is needed,
// before anything is written or launched.
func pickPlanner(preferred model.Backend, onPath func(model.Backend) bool) (planner, error) {
	for _, p := range planners {
		if p.backend == preferred && onPath(p.backend) {
			return p, nil
		}
	}
	for _, p := range planners {
		if onPath(p.backend) {
			return p, nil
		}
	}
	have := "no AI CLI"
	if installed := installedCLIs(); len(installed) > 0 {
		have = strings.Join(installed, ", ")
	}
	return planner{}, fmt.Errorf("planning needs claude (Claude Code) or codex on PATH; %s cannot run orch's planning skills. "+
		"Install one (https://docs.anthropic.com/en/docs/claude-code or https://github.com/openai/codex), "+
		"or write specs/ by hand and `orch atomize --apply`", have)
}

// premiumBackend is the CLI of tasks.json's meta.default_premium_model, the
// model init and start chose for the project's hardest work ("claude/opus"),
// or "" when the project names none.
func premiumBackend(meta model.Meta) model.Backend {
	raw, ok := meta.Extra["default_premium_model"]
	if !ok {
		return ""
	}
	var key string
	if err := json.Unmarshal(raw, &key); err != nil {
		return ""
	}
	backend, _, _ := strings.Cut(key, "/")
	return model.Backend(backend)
}

// installPlanningSkills puts the embedded skills in the planner's skills
// directory (~/.claude/skills, or codex's), naming the directory when
// something was written there; a copy the user edited is kept.
func installPlanningSkills(out io.Writer, pl planner) error {
	all, err := skills.List()
	if err != nil {
		return err
	}
	var installed, kept []string
	dir := ""
	for _, s := range all {
		res, err := skills.Install(s, pl.target, skills.Options{})
		if err != nil {
			return fmt.Errorf("installing the %s skill: %w", s.Name, err)
		}
		dir = filepath.Dir(filepath.Dir(res.Path)) // <dir>/<skill>/SKILL.md
		switch res.Action {
		case skills.ActionInstalled, skills.ActionUpdated:
			installed = append(installed, s.Name)
		case skills.ActionSkipped:
			kept = append(kept, s.Name)
		}
	}
	if len(installed) > 0 {
		_, _ = fmt.Fprintf(out, "✓ installed %s skills in %s: %s\n", pl.backend, dir, strings.Join(installed, ", "))
	}
	if len(kept) > 0 {
		_, _ = fmt.Fprintf(out, "  kept your edited copy of: %s (`orch install-skills --force` replaces it)\n", strings.Join(kept, ", "))
	}
	return nil
}

// rerouteToInstalled moves every task whose model needs a CLI that is not
// installed to the same tier's route on one that is, saying each move, and
// returns how many moved. A model the project's router lacks is judged by the
// packaged route of that name, else by its `backend/` prefix at the standard
// tier. A tier no installed CLI serves is reported and left as it is.
func rerouteToInstalled(tf *model.TasksFile, rtr, packaged router.Router, installed func(model.Backend) bool, say func(string, ...any)) int {
	moved := 0
	for i, t := range tf.Tasks {
		entry, ok := rtr[t.Model]
		if !ok {
			if entry, ok = packaged[t.Model]; !ok {
				var err error
				if entry, err = router.InferEntry(t.Model, model.TierStandard); err != nil {
					continue // validation names it
				}
			}
		}
		if installed(entry.Backend) {
			continue
		}
		to := rtr.ForTier(entry.Tier, installed)
		if to == "" {
			say("! %s: %s needs %s, which is not on PATH, and no installed CLI has a %s route", t.ID, t.Model, entry.Backend, entry.Tier)
			continue
		}
		say("↪ %s: %s → %s (%s is not on PATH)", t.ID, t.Model, to, entry.Backend)
		tf.Tasks[i].Model = to
		moved++
	}
	return moved
}

// printStartEstimate prints the estimate of the whole plan and returns how
// many tasks a run would dispatch. Status comes from the database: tasks.json
// does not know it.
func printStartEstimate(ctx context.Context, flags *projectFlags, out io.Writer) (ready int, err error) {
	p, err := openProject(ctx, flags)
	if err != nil {
		return 0, err
	}
	defer func() {
		if cerr := p.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("closing the project database: %w", cerr)
		}
	}()
	tasks, err := p.Tasks(ctx)
	if err != nil {
		return 0, err
	}
	e, err := p.EstimateTasks(ctx, tasks, "", 0)
	if err != nil {
		return 0, err
	}
	printEstimate(out, e)
	return len(e.Tasks), nil
}

// runWithDashboard starts `orch dashboard` in the background, prints where it
// is, then runs the first tasks in the foreground. When the run ends the
// dashboard keeps serving until Ctrl-C — on a terminal; a script gets its
// exit code instead of a process that never ends.
func runWithDashboard(cmd *cobra.Command, root string, say func(string, ...any)) error {
	// os.Args[0], not os.Executable: it is how this orch was invoked, found
	// on PATH like any command, and also what a test harness named it.
	self := os.Args[0]
	dash := exec.Command(self, "dashboard", "--port", "0", "--project-root", root) // #nosec G204 G702 -- this orch, as it was invoked, with fixed arguments
	stdout, err := dash.StdoutPipe()
	if err != nil {
		return fmt.Errorf("starting the dashboard: %w", err)
	}
	if err := dash.Start(); err != nil {
		say("! the dashboard did not start (%v); the run goes on without it", err)
		dash = nil
	} else if url := dashboardURL(stdout, 10*time.Second); url != "" {
		say("→ dashboard: %s", url)
	} else {
		say("! the dashboard did not say where it listens; `orch dashboard` opens it")
	}

	run := exec.CommandContext(cmd.Context(), self, "run", "--max-tasks", strconv.Itoa(startFirstRun), "--project-root", root) // #nosec G204 G702 -- this orch, as it was invoked, with fixed arguments
	run.Stdin, run.Stdout, run.Stderr = cmd.InOrStdin(), cmd.OutOrStdout(), cmd.ErrOrStderr()
	runErr := run.Run()
	if dash != nil {
		if onTerminal(cmd.OutOrStdout()) {
			say("The dashboard keeps serving; Ctrl-C stops it.")
		} else if err := dash.Process.Kill(); err != nil {
			say("! stopping the dashboard: %v", err)
		}
		// Ctrl-C or the kill ends it with a signal, which is how it is meant
		// to end; only a wait that could not happen is worth saying.
		var exited *exec.ExitError
		if err := dash.Wait(); err != nil && !errors.As(err, &exited) {
			say("! waiting for the dashboard: %v", err)
		}
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return withExitCode(exitErr.ExitCode(), errors.New("orch run failed"))
	}
	if runErr != nil {
		return fmt.Errorf("running the first tasks: %w", runErr)
	}
	return nil
}

func onTerminal(w io.Writer) bool {
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	st, err := f.Stat()
	return err == nil && st.Mode()&os.ModeCharDevice != 0
}

// dashboardURL reads the dashboard's banner for its URL, then drains the rest
// so the child never blocks on a full pipe.
func dashboardURL(r io.Reader, wait time.Duration) string {
	found := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(r)
		sent := false
		for sc.Scan() {
			if _, url, ok := strings.Cut(sc.Text(), "running on "); ok && !sent {
				found <- strings.TrimSpace(url)
				sent = true
			}
		}
		if !sent {
			close(found)
		}
	}()
	select {
	case url := <-found:
		return url
	case <-time.After(wait):
		return ""
	}
}

// errNoCLI is what `orch start` and the welcome page say when no AI CLI is
// installed: claude first, since it is the one orch knows best at planning.
var errNoCLI = errors.New("no AI CLI on PATH (claude, codex, gemini, opencode, agy, muse or pi); " +
	"install one — claude or codex plans the work: https://docs.anthropic.com/en/docs/claude-code")

// startBackends are the CLIs orch dispatches to, in the order it names them.
var startBackends = []model.Backend{model.BackendClaude, model.BackendCodex, model.BackendGemini, model.BackendOpencode, model.BackendAgy, model.BackendMuse, model.BackendPi}

// installedCLIs names the backends on PATH.
func installedCLIs() []string {
	var installed []string
	for _, b := range startBackends {
		if router.OnPath(b) {
			installed = append(installed, string(b))
		}
	}
	return installed
}

// scaffoldForStart creates a project at root with every default and two
// questions, report_findings (#536) and the progress report (#625) — no by
// default, and consent nil under --yes keeps report_findings' no and leaves
// the progress report unanswered: models from the CLIs on PATH, no sample task, and
// agents in the checkout when there is nowhere to open a pull request.
func scaffoldForStart(ctx context.Context, root string, consent func(string) (bool, error), say func(string, ...any)) error {
	lists, failed := scaffold.DiscoverModels(ctx, router.OnPath)
	tiers, err := scaffold.InstalledTierDefaults(router.OnPath, lists)
	if err != nil {
		return err
	}
	send := false
	var progress *bool
	if consent != nil {
		if send, err = consent(reportFindingsQuestion); err != nil {
			return err
		}
		// The progress report of `orch run` (#625): asked here too, and left
		// unanswered under --yes for the first interactive run to ask.
		yes, err := consent(progressReportQuestion(config.Defaults().Notifications.Progress.EveryMin))
		if err != nil {
			return err
		}
		progress = &yes
	}
	res, err := scaffold.Run(scaffold.Options{Root: root, TierDefaults: tiers, NoSampleTask: true, ReportFindings: send, ProgressReport: progress})
	if err != nil {
		return fmt.Errorf("scaffolding %s: %w", root, err)
	}
	say("✓ orch project created in %s (premium %s · standard %s · cheap %s)",
		res.Root, orBlankTier(tiers["premium"]), orBlankTier(tiers["standard"]), orBlankTier(tiers["cheap"]))
	routes, err := scaffold.SeedInstalledRoutes(root, router.OnPath, lists)
	if err != nil {
		return fmt.Errorf("adding the routes of the installed CLIs: %w", err)
	}
	say("✓ model_router.yaml: %d routes for the CLIs on PATH", len(routes))
	if line := discoveryLine(root, lists, failed); line != "" {
		say("· models: %s", line)
	}
	say("%s", reportFindingsLine(send))
	return runLocallyWhenNoForge(root, true, say)
}

// readyPlan takes a planned tasks.json to dispatchable: tasks moved to an
// installed CLI, missing routes added, the DAG validated, orch's agent rules
// granted (ask nil grants without asking), and the estimate printed. It
// returns how many tasks a run would dispatch.
func readyPlan(ctx context.Context, scoped *projectFlags, paths config.Paths, tf model.TasksFile,
	ask func(string) (bool, error), out io.Writer, noPerms bool) (int, error) {
	say := func(format string, a ...any) { _, _ = fmt.Fprintf(out, format+"\n", a...) }
	rtr, err := router.Load(paths.RouterYAML())
	if err != nil {
		return 0, err
	}
	packaged, err := scaffold.PackagedRouter()
	if err != nil {
		return 0, err
	}
	if moved := rerouteToInstalled(&tf, rtr, packaged, router.OnPath, say); moved > 0 {
		// Written under the task editor's lock, the same moves applied to
		// tasks.json as it is now (#531).
		quiet := func(string, ...any) {}
		if _, err := project.MutateTasks(paths.StateDir(), paths.TasksJSON(), true, func(f *model.TasksFile) error {
			rerouteToInstalled(f, rtr, packaged, router.OnPath, quiet)
			return nil
		}); err != nil {
			return 0, err
		}
	}
	// A model on an installed CLI that the router lacks gets its route, as
	// `orch router add-missing` would add it.
	if missing := rtr.MissingModels(tf.Tasks); len(missing) > 0 {
		added, _, err := router.AddMissing(paths.RouterYAML(), missing, model.TierStandard)
		if err != nil {
			return 0, err
		}
		if len(added) > 0 {
			say("✓ model_router.yaml: added %s (tier standard; review it)", strings.Join(added, ", "))
		}
		if rtr, err = router.Load(paths.RouterYAML()); err != nil {
			return 0, err
		}
	}
	var problems []string
	for _, p := range graph.Validate(tf.Tasks, rtr.Keys()) {
		if p.Severity == graph.SeverityError {
			problems = append(problems, p.Message)
		}
	}
	if len(problems) > 0 {
		for _, p := range problems {
			say("✗ %s", p)
		}
		return 0, fmt.Errorf("tasks.json has %d problem(s); fix them (`orch validate` lists them) and run `orch start` again", len(problems))
	}
	say("✓ tasks.json: %s, DAG valid, every model routed", plural(len(tf.Tasks), "task"))
	// orch's rules for the CLIs the plan routes to, now that it is routed
	// (#400). --yes writes them, agy's in the user's home included.
	if err := grantPermissions(ask, out, paths.Root, usedBackends(tf.Tasks, rtr, paths.TasksJSON()), noPerms); err != nil {
		return 0, err
	}
	return printStartEstimate(ctx, scoped, out)
}
