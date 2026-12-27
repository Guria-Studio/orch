package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/recipe"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/templates"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// newInitCmd ports `orch init` (orchestrator/init_cmd.py's `run_init_cli`).
//
// Two modes, and which one runs is decided the way Python decides it: passing
// any scaffolder argument — a path, `--template`, `--force`, `--sdd`,
// `--project-name` — means batch. Passing none means the operator typed
// `orch init` and wants to be asked.
//
// That rule is worth keeping rather than replacing with a `--yes` flag: the
// arguments themselves are the statement of intent. Someone who has typed out
// `--template python-api` has already answered the wizard's main question, and
// being asked it again is the tool not listening.
//
// Exit codes match Python's: 0 success or a declined confirm gate, 1 a
// conflict or a write failure.
func newInitCmd(flags *projectFlags) *cobra.Command {
	var (
		template    string
		projectName string
		force       bool
		sdd         bool
		noFindings  bool
		findings    bool
		advanced    bool
		models      []string
		noPerms     bool
		recipeName  string
		recipeArgs  recipeFlags
	)

	cmd := &cobra.Command{
		Use:   "init [PATH]",
		Short: "Scaffold a new orch project",
		Long: "Scaffold a new orch project.\n\n" +
			"With no arguments, asks four questions (project id, template, recipe, confirm) and shows " +
			"everything it is about to write before writing any of it; --advanced asks the rest.\n" +
			"The project goes in the current directory, with the default models of the AI CLIs on PATH.\n" +
			"With a path or any of the flags below, scaffolds directly.\n\n" +
			"Templates: " + strings.Join(templates.Names(), ", "),
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			opts := scaffold.Options{
				Template: template,
				Name:     projectName,
				Force:    force,
				SDD:      sdd,

				ReportFindings: findings && !noFindings,

				Recipe: recipeName, RecipeExec: recipeArgs.exec, RecipeReview: recipeArgs.review,
				OCRProvider: recipeArgs.ocrProvider, WorkBranch: recipeArgs.workBranch,
			}
			if recipeName == "" && recipeArgs.given() {
				return withExitCode(2, errors.New("--exec, --review, --ocr-provider and --work-branch need --recipe"))
			}
			if len(args) == 1 {
				opts.Root = args[0]
			}

			// Python's `_is_scaffolder_flag_provided`: a path or any of the
			// flags means batch.
			batch := opts.Root != "" || template != "" || projectName != "" || force || sdd || noFindings || findings || len(models) > 0 || recipeName != ""
			// Each installed CLI's current models, before the wizard shows a
			// tier default: a packaged route its CLI no longer lists is not
			// one (#397). Bounded per CLI; a failure keeps the packaged routes.
			var why scaffold.ListFailures
			opts.Models, why = scaffold.DiscoverModelsForChoice(cmd.Context(), router.OnPath)
			failed := why.Backends()
			chosen, err := scaffold.ParseModelChoices(models, opts.Models, why)
			if err != nil {
				return withExitCode(2, err)
			}
			opts.Chosen = chosen
			var term *scaffold.WizardIO
			if !batch {
				var confirmed bool
				var err error
				term = scaffold.NewWizardIO(cmd.InOrStdin(), cmd.OutOrStdout())
				opts, confirmed, err = scaffold.Wizard(term, opts, advanced)
				if err != nil {
					return err
				}
				if !confirmed {
					// Declining is the gate working, not a failure. Python
					// returns 0 here too, and the wizard has already printed
					// "Aborted. Nothing written."
					return nil
				}
				// Asked once, no by default; batch keeps the default.
				send, err := term.ConfirmOrNo(reportFindingsQuestion)
				if err != nil {
					return err
				}
				opts.ReportFindings = send
				// And the progress report of `orch run` (#625), the same way;
				// batch leaves the key absent, which is off.
				progress, err := term.ConfirmOrNo(progressReportQuestion(config.Defaults().Notifications.Progress.EveryMin))
				if err != nil {
					return err
				}
				opts.ProgressReport = &progress
			}
			if opts.Root == "" {
				cwd, err := os.Getwd()
				if err != nil {
					return fmt.Errorf("resolving the current directory: %w", err)
				}
				opts.Root = cwd
			}
			if opts.BaseBranch == "" {
				opts.BaseBranch = repoBranch(opts.Root)
			}
			if opts.TierDefaults == nil {
				// Batch decides what the wizard would have: the models of the
				// CLIs that are installed (#376).
				tiers, err := scaffold.InstalledTierDefaults(router.OnPath, opts.Models)
				if err != nil {
					return err
				}
				opts.TierDefaults = scaffold.ChosenTierDefaults(tiers, opts.Chosen)
			}

			// A refused recipe writes no project.
			rcp := recipeRequest(opts)
			if err := recipe.Check(rcp); err != nil {
				return withExitCode(2, err)
			}

			res, err := scaffold.Run(opts)
			if err != nil {
				var conflict *scaffold.ConflictError
				if errors.As(err, &conflict) {
					// The conflict message is a list of paths and the flag
					// that overrides it — already the whole story, so it goes
					// out without a second sentence wrapped around it.
					return err
				}
				var notFound *templates.NotFoundError
				if errors.As(err, &notFound) {
					return err
				}
				return fmt.Errorf("scaffolding %s: %w", opts.Root, err)
			}

			var applied recipe.Report
			if recipe.Executor(rcp.Recipe) != "" {
				rcp.Root, rcp.New = res.Root, true
				if applied, err = recipe.Apply(rcp); err != nil {
					return fmt.Errorf("the project is initialized, but the %s recipe failed: %w", rcp.Recipe, err)
				}
			}

			recordInitTemplate(res.Root, opts.Template)
			// "First:" names the branch tasks will start from, which a recipe
			// changes.
			shown := opts
			if recipe.Executor(rcp.Recipe) != "" {
				shown.BaseBranch = rcp.BaseBranch()
			}
			printInitResult(cmd, res, shown, discoveryLine(res.Root, opts.Models, failed))
			// Economic and Own decided where finished tasks go.
			if recipe.Executor(rcp.Recipe) == "" {
				if err := runLocallyWhenNoForge(res.Root, false, func(format string, a ...any) {
					_, _ = fmt.Fprintf(cmd.OutOrStdout(), format+"\n", a...)
				}); err != nil {
					return fmt.Errorf("the project is initialized, but %w", err)
				}
			}
			// orch's rules for the CLIs the project routes to (#400): the
			// wizard asks, Enter accepts; batch writes them. A failure here
			// is reported, but the project is already written.
			var ask func(string) (bool, error)
			if term != nil {
				ask = term.Confirm
			}
			if err := grantPermissions(ask, false, cmd.OutOrStdout(), res.Root, projectBackends(res.Root), noPerms); err != nil {
				return fmt.Errorf("the project is initialized, but %w", err)
			}
			if recipe.Executor(rcp.Recipe) != "" {
				printRecipeReport(cmd.OutOrStdout(), rcp.Recipe, applied)
			}
			return nil
		},
	}

	cmd.Flags().StringVar(&template, "template", "",
		"Project template ("+strings.Join(templates.Names(), ", ")+"); omit for a blank project")
	cmd.Flags().StringVar(&projectName, "project-name", "",
		"Name used in generated files; default = the directory name")
	cmd.Flags().BoolVar(&force, "force", false,
		"Overwrite an existing project's files")
	cmd.Flags().BoolVar(&sdd, "sdd", false,
		"Also scaffold the openspec/ layout")
	cmd.Flags().BoolVar(&findings, "report-findings", false,
		"Write report_findings.enabled: true: agents queue the bugs they find in orch, and you review each before it is sent (off by default)")
	cmd.Flags().BoolVar(&noFindings, "no-report-findings", false,
		"Write report_findings.enabled: false, the default (kept for scripts that pass it)")
	cmd.Flags().BoolVar(&noPerms, "no-permissions", false,
		"Do not allow orch's agent rules in the settings of the CLIs the project uses; orch claude-permissions / orch agy-permissions add them later")
	cmd.Flags().StringArrayVar(&models, "model", nil,
		"Run CLI on MODEL, one it lists (CLI=MODEL, repeatable): for a CLI no orch route runs, e.g. an opencode with only free models; orch does not know their cost, so it never picks one itself")
	cmd.Flags().StringVar(&recipeName, "recipe", "",
		"Who does the work: simple (what init writes), economic or own; see `orch recipe --help`")
	recipeArgs.register(cmd)
	cmd.Flags().BoolVar(&advanced, "advanced", false,
		"Also ask the project root, state backend, budget preset, spec root, tier models and openspec layout")
	return cmd
}

// printInitResult is the banner, ported from `_print_next_steps`.
//
// The router line comes first among the notes because it is the one that
// changed: `orch init` now routes a template's own models, and saying so is
// what stops an operator from wondering whether they still need to.
func printInitResult(cmd *cobra.Command, res scaffold.Result, opts scaffold.Options, models string) {
	out := cmd.OutOrStdout()
	// A failed write to stdout is not something this command can act on —
	// the project is already scaffolded and the banner is the last thing it
	// does. The exit code, not this text, is what a script reads.
	say := func(format string, args ...any) {
		_, _ = fmt.Fprintf(out, format+"\n", args...)
	}

	say("")
	say("✓ orch project initialized at %s", res.Root)
	if len(res.RoutesAdded) > 0 {
		say("✓ model_router.yaml: added %d route(s) for the template's tasks — %s",
			len(res.RoutesAdded), strings.Join(res.RoutesAdded, ", "))
		say("  (tier defaults to `standard`; review it, it drives the budget gate)")
	}
	for _, key := range res.RoutesUninferable {
		say("! model_router.yaml: cannot infer a backend for %q (no `backend/` prefix) — add it by hand", key)
	}
	for _, warning := range res.Warnings {
		say("! %s", warning)
	}
	if models != "" {
		say("· models: %s", models)
	}

	say("")
	in := ""
	if wd, err := os.Getwd(); err != nil || wd != res.Root {
		in = " --project-root " + res.Root
	}
	if problem := worktree.BaseProblem(res.Root, opts.BaseBranch); problem != "" {
		say("First: %s", problem)
		say("")
	}
	switch {
	case opts.Template != "":
		say("Next: run the tasks it came with (`orch tasks%s` lists them):", in)
		say("    orch run%s", in)
	case res.SampleTask != "":
		say("Next: watch an agent do the sample task (%s), then plan your own:", res.SampleTask)
		say("    orch run%s", in)
	default:
		say("Next: install an AI CLI (claude is the one orch knows best) and check it with `orch doctor`.")
	}
	say("")
	say("Plan what you want to build:")
	for _, line := range planSteps() {
		say("    %s", line)
	}
	say("")
	say("Config: %s/.orchestrator/config.yaml", res.Root)
	say("  One file. `budgets.yaml` and `dashboard.yaml` are optional overrides")
	say("  that deep-merge on top if you drop them in the project root.")
	say("")
	say("%s", reportFindingsLine(opts.ReportFindings))
}

// discoveryLine is init's and start's one line about the models (#547),
// counted against the router the project was just scaffolded with. A router
// that does not load counts no routes; `orch router validate` says why.
func discoveryLine(root string, lists scaffold.ModelLists, failed []model.Backend) string {
	r, _ := router.Load(filepath.Join(root, ".orchestrator", "model_router.yaml"))
	return scaffold.DiscoverySummary(router.OnPath, lists, failed, r)
}

// reportFindingsQuestion is init's and start's consent question (#536).
const reportFindingsQuestion = "Send orch the bugs your agents find in it? You review each one before it is sent."

// reportFindingsNotice is what init and start say when the operator turned
// report_findings on: agents queue, the operator sends (#536).
const reportFindingsNotice = "report_findings is on: your agents queue the bugs they find in orch, and nothing is sent until you " +
	"review it with `orch findings`.\n" +
	"  Turn it off with report_findings.enabled: false in .orchestrator/config.yaml."

// reportFindingsOff is what init and start say when report_findings stays
// off, a new project's default: what it would do, and how to turn it on.
const reportFindingsOff = "report_findings is off: with it on, your agents queue the bugs they find in orch for you to review; " +
	"nothing leaves this machine until you send one with `orch findings`, as a public issue under your gh login.\n" +
	"  Turn it on with `orch init --report-findings` in a new project, or report_findings.enabled: true in .orchestrator/config.yaml."

// reportFindingsLine is init's and start's one notice about report_findings.
func reportFindingsLine(on bool) string {
	if on {
		return reportFindingsNotice
	}
	return reportFindingsOff
}

// planSteps is how init and an empty `orch run` say to plan the work:
// `orch start` (#377) installs the planning skills and has claude plan it.
func planSteps() []string {
	return []string{`orch start "<what you want to build>"`}
}

// runLocallyWhenNoForge decides, for a project just scaffolded in a
// repository, whether finished tasks open pull requests or merge here, and
// says which either way (#455). Pull requests need a remote on GitHub and gh
// signed in to it; without one of them vcs.provider becomes local and each
// finished task is merged into the base here, since no pull request could be
// opened. A GitLab remote also falls back here: glab is used only when the
// config names gitlab, which init says how to do. A directory that is not a
// repository yet is left alone; worktree.BaseProblem already says what to run
// there. inPlace is `orch start`, which runs at once: with no commit to
// branch from yet, its agents work in the checkout instead (#377).
func runLocallyWhenNoForge(root string, inPlace bool, say func(string, ...any)) error {
	remotes, err := exec.Command("git", "-C", root, "remote").Output() // #nosec G204 -- fixed git subcommand on the project root
	if err != nil {
		return nil
	}
	why := "no git remote"
	later := "On GitHub later: push the base branch, then set vcs.provider: github in .orchestrator/config.yaml."
	if names := strings.Fields(string(remotes)); len(names) > 0 {
		host, slug := remoteHost(root, names)
		switch {
		case !onPath("gh"):
			why = "gh is not installed"
			later = "To open pull requests instead: install gh, `gh auth login`, then set vcs.provider: github in .orchestrator/config.yaml."
		case host != "" && ghSignedIn(host):
			say("✓ GitHub remote (%s) and gh signed in: each finished task is pushed to its own branch and opens a pull request "+
				"there, instead of being merged here (vcs.provider: github).", strings.TrimSuffix(host+"/"+slug, "/"))
			return nil
		case host == "github.com":
			why = "gh is not signed in to github.com"
			later = "To open pull requests instead: `gh auth login`, then set vcs.provider: github in .orchestrator/config.yaml."
		default:
			why = "the remote is not on GitHub"
			if host != "" {
				why = "the remote is on " + host + ", not GitHub"
			}
			later = "On GitLab: sign glab in, then set vcs.provider: gitlab and vcs.host: <host> in .orchestrator/config.yaml " +
				"to open merge requests instead."
		}
	}
	inPlace = inPlace && worktree.BaseProblem(root, repoBranch(root)) != ""
	if err := scaffold.RunLocally(root, inPlace); err != nil {
		return fmt.Errorf("configuring a project with %s: %w", why, err)
	}
	if inPlace {
		say("✓ %s: agents work in this directory, without branches or pull requests "+
			"(once it has a commit, turn dispatch.worktree_mode on to have each task merged in locally)", why)
		return nil
	}
	say("✓ %s: each task is merged into the base branch here once it passes — no push, no pull request (vcs.provider: local).\n"+
		"  %s", why, later)
	return nil
}

// remoteHost is the host and slug of origin, or of the first remote when
// there is no origin.
func remoteHost(root string, names []string) (host, slug string) {
	name := names[0]
	if slices.Contains(names, "origin") {
		name = "origin"
	}
	url, err := exec.Command("git", "-C", root, "remote", "get-url", name).Output() // #nosec G204 -- fixed git subcommand; name is one of the repository's own remotes
	if err != nil {
		return "", ""
	}
	return vcs.RemoteHost(strings.TrimSpace(string(url)))
}

func onPath(bin string) bool {
	_, err := exec.LookPath(bin)
	return err == nil
}

// ghSignedIn reports whether gh is signed in to host (`gh auth status
// --hostname`), bounded so an unreachable network cannot hold init. A host
// gh is signed in to is a GitHub, github.com or an Enterprise one.
func ghSignedIn(host string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "gh", "auth", "status", "--hostname", host).Run() == nil // #nosec G204 -- fixed gh subcommand; host comes from the repository's remote
}

// repoBranch is the branch HEAD names in dir's repository — known even before
// the first commit — or "" outside a repository.
func repoBranch(dir string) string {
	out, err := exec.Command("git", "-C", dir, "symbolic-ref", "--short", "HEAD").Output() // #nosec G204 -- fixed git arguments; dir is the project root
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
