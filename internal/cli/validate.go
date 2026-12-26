package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"slices"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/pyfmt"
	"github.com/Guria-Studio/orch/internal/router"
)

// validateProjectJSON is `validate --json`'s `project` object.
type validateProjectJSON struct {
	ID   string `json:"id"`
	Root string `json:"root"`
}

// validateSummaryJSON is `validate --json`'s `summary` object.
type validateSummaryJSON struct {
	Total    int           `json:"total"`
	ByKind   *orderedCount `json:"by_kind"`
	Errors   int           `json:"errors"`
	Warnings int           `json:"warnings"`
}

// validatePayload is the full `validate --json` payload, field for field
// against `_run_validate_subcommand`'s dict (orchestrator/orch.py) for the
// checks Go actually runs. See newValidateCmd's doc comment for what is
// deliberately NOT ported.
type validatePayload struct {
	Project  validateProjectJSON `json:"project"`
	Errors   []graph.Problem     `json:"errors"`
	Summary  validateSummaryJSON `json:"summary"`
	ExitCode int                 `json:"exit_code"`
	// Advice (F28) is Go only. It is not in Errors, not in Summary and not in
	// ExitCode, and with none the key is absent.
	Advice []graph.Problem `json:"advice,omitempty"`
}

// newValidateCmd ports `orch validate` (orchestrator/orch.py's
// _run_validate_subcommand) — static checks with no dispatch and no
// subprocess probes, so it works on a project that has never been run.
//
// Ported: config load, router load, tasks load — each tolerant, each
// producing its own error entry on failure rather than aborting — then
// `graph.Validate` (schema, dependencies, cycles, unresolved routes) once
// tasks parse. Same exit-code convention as Python: 0 clean, 1 warnings
// only, 2 any error.
//
// Go only: the spec check (specProblems, #341/#342) reports, as
// `spec.missing` warnings, every specRef whose file or heading is missing
// from the working tree or from the base ref a task's worktree starts from.
// It is the first check that emits a warning, so it is what makes exit 1
// reachable.
//
// Go only too: graph.Advise (F28), what is worth a look before a run — a task
// too big for its small route, a task with no estimate. It has its own list,
// which the counts and the exit code leave out. It is also the one check that
// goes by the database's statuses (withLastStatuses): no other needs a
// database.
//
// Go only as well: graph.CheckClosers (F30), with verify.e2e_smoke set, the
// packages and phases with no closing task and the closing tasks whose route
// does not do. Finished ones are left out, by the last run's statuses too.
//
// Deliberately NOT ported, all Python-only checks with no Go home yet:
// `preflight.validate_config_shape` (config.yaml key/type shape),
// `preflight.validate_preset_sanity` (budgets preset vs typical dispatch
// size — no internal/budget preset-sanity check exists), and
// `preflight.validate_files_writable` (the `--files` flag). `--files` is
// still registered, so passing it is a clear error rather than cobra's
// opaque "unknown flag" — matching the project's own precedent (`task set
// --model`). See docs/history/brainstorm/go-migration-notes.md.
func newValidateCmd(flags *projectFlags) *cobra.Command {
	var asJSON, checkFiles bool
	cmd := &cobra.Command{
		Use:   "validate",
		Short: "Static validation of tasks.json + routing (schema, deps, cycles, routes)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if checkFiles {
				return fmt.Errorf(
					"--files is not implemented yet — preflight.validate_files_writable " +
						"has no Go port (see docs/history/brainstorm/go-migration-notes.md)")
			}

			paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
			if err != nil {
				return withExitCode(2, err)
			}

			var problems, advice []graph.Problem

			cfg, cfgErr := config.Load(paths.ConfigYAML, paths.Root)
			if cfgErr != nil {
				problems = append(problems, graph.Problem{
					Field:    "config",
					Kind:     "schema.config",
					Message:  fmt.Sprintf("config load failed: %v", cfgErr),
					Severity: graph.SeverityError,
				})
			}

			var routerKeys []string
			smallRoute := func(string) bool { return false }
			route := func(string) (model.RouteEntry, bool) { return model.RouteEntry{}, false }
			rtr, routerErr := router.Load(paths.RouterYAML())
			switch {
			case routerErr == nil:
				routerKeys = rtr.Keys()
				smallRoute = rtr.SmallTasks
				route = func(key string) (model.RouteEntry, bool) { e, ok := rtr[key]; return e, ok }
			case errors.Is(routerErr, os.ErrNotExist):
				problems = append(problems, graph.Problem{
					Field:       "model_router.yaml",
					Kind:        "router.missing",
					Message:     fmt.Sprintf("router file not found: %s", paths.RouterYAML()),
					Remediation: strPtr("Run `orch init` to scaffold, or create the file by hand."),
					Severity:    graph.SeverityError,
				})
			default:
				problems = append(problems, graph.Problem{
					Field:    "model_router.yaml",
					Kind:     "router.parse",
					Message:  fmt.Sprintf("router load failed: %v", routerErr),
					Severity: graph.SeverityError,
				})
			}
			// With no router there is nothing to check; with no config, no
			// handover_to.
			var handoverTo []string
			if cfgErr == nil {
				handoverTo = cfg.Config.Supervision.HandoverTo
			}
			problems = append(problems, handoverProblems(rtr, handoverTo)...)

			tf, tasksErr := project.Definitions(paths.TasksJSON())
			switch {
			case tasksErr == nil:
				var routes []string
				if len(routerKeys) > 0 {
					routes = routerKeys
				}
				problems = append(problems, graph.Validate(tf.Tasks, routes)...)
				current := tf.Tasks
				if cfgErr == nil {
					problems = append(problems, specProblems(paths.Root, cfg.Config.SpecRoot, cfg.Config.Dispatch.BaseBranch, tf.Tasks)...)
					current = withLastStatuses(cmd.Context(), paths, cfg.Config, tf.Tasks)
				}
				for _, a := range graph.Advise(current, smallRoute) {
					advice = append(advice, a.Problem())
				}
				if cfgErr == nil && cfg.Config.Verify.E2EByMoment() {
					closers, closerAdvice := graph.CheckClosers(current, route)
					problems = append(problems, closers...)
					advice = append(advice, closerAdvice...)
				}
			case errors.Is(tasksErr, os.ErrNotExist):
				problems = append(problems, graph.Problem{
					Field:       "tasks.json",
					Kind:        "tasks.missing",
					Message:     fmt.Sprintf("tasks file not found: %s", paths.TasksJSON()),
					Remediation: strPtr("Run `orch init` to scaffold, or create tasks.json by hand."),
					Severity:    graph.SeverityError,
				})
			default:
				problems = append(problems, graph.Problem{
					Field:    "tasks.json",
					Kind:     "tasks.parse",
					Message:  fmt.Sprintf("tasks load failed: %v", tasksErr),
					Severity: graph.SeverityError,
				})
			}

			payload := buildValidatePayload(paths, problems)
			payload.Advice = advice

			if asJSON {
				if err := printCompactJSON(cmd.OutOrStdout(), payload); err != nil {
					return err
				}
			} else if err := renderValidateReport(cmd, payload); err != nil {
				return err
			}
			if payload.ExitCode != 0 {
				return withSilentExitCode(payload.ExitCode)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Emit the full validation report as JSON on stdout")
	cmd.Flags().BoolVar(&checkFiles, "files", false,
		"Also check that parent dirs of each task.files[] entry exist + are writable (not implemented yet)")
	return cmd
}

// handoverProblems reports the written hand-over targets (F29) that a small
// task cannot go to: a small route's escalation_model that is small too, and a
// key of supervision.handover_to that is not a route or is small. With no
// small route nothing is ever handed over, so there is nothing to report. An
// escalation_model that is not a route does not reach here: router.Load
// refuses it.
func handoverProblems(rtr router.Router, handoverTo []string) []graph.Problem {
	var out []graph.Problem
	add := func(field, kind, message, remediation string) {
		out = append(out, graph.Problem{
			Field: field, Kind: kind, Message: message,
			Remediation: strPtr(remediation), Severity: graph.SeverityError,
		})
	}
	anySmall := false
	for _, key := range rtr.Keys() {
		if !rtr.SmallTasks(key) {
			continue
		}
		anySmall = true
		if to := rtr[key].EscalationModel; to != nil && rtr.SmallTasks(*to) {
			add("model_router.yaml", "router.escalation_small",
				fmt.Sprintf("entry %s has escalation_model %s, which is a task_size: small route",
					pyfmt.Quote(key), pyfmt.Quote(*to)),
				"Point escalation_model at a route that is not task_size: small, or remove it.")
		}
	}
	if !anySmall {
		return nil
	}
	const field, kind = "supervision.handover_to", "config.handover_to"
	for _, key := range handoverTo {
		if _, ok := rtr[key]; !ok {
			add(field, kind, fmt.Sprintf("%s names %s, which is not a route in model_router.yaml",
				field, pyfmt.Quote(key)),
				"Use a route key of model_router.yaml, or remove it from handover_to.")
		} else if rtr.SmallTasks(key) {
			add(field, kind, fmt.Sprintf("%s names %s, which is a task_size: small route",
				field, pyfmt.Quote(key)),
				"Use a route that is not task_size: small, or remove it from handover_to.")
		}
	}
	return out
}

// withLastStatuses is a copy of tasks with the status the last run left in the
// database, which is where `done` is written; tasks.json keeps the status it
// was saved with (review checklist rule 30). With no database, or one that
// cannot be read, the tasks come back as they are: a static check does not
// fail, or say anything, because of it.
func withLastStatuses(ctx context.Context, paths config.Paths, cfg config.Config, tasks []model.Task) []model.Task {
	statuses, err := project.LastStatuses(ctx, paths, cfg)
	if err != nil {
		slog.Debug("validate: the statuses of the last run could not be read", "err", err)
		return tasks
	}
	out := slices.Clone(tasks)
	for i := range out {
		if status, ok := statuses[out[i].ID]; ok {
			out[i].Status = status
		}
	}
	return out
}

// buildValidatePayload groups problems by kind and computes the exit code,
// mirroring Python's `exit_code_for_errors`: 0 none, 2 any "error" severity,
// 1 warnings only.
func buildValidatePayload(paths config.Paths, problems []graph.Problem) validatePayload {
	if problems == nil {
		problems = []graph.Problem{}
	}
	byKind := newOrderedCount()
	errCount, warnCount := 0, 0
	for _, p := range problems {
		byKind.Add(p.Kind, 1)
		if p.Severity == graph.SeverityError {
			errCount++
		} else {
			warnCount++
		}
	}
	exitCode := 0
	switch {
	case errCount > 0:
		exitCode = 2
	case warnCount > 0:
		exitCode = 1
	}
	return validatePayload{
		Project: validateProjectJSON{ID: paths.ID, Root: paths.Root},
		Errors:  problems,
		Summary: validateSummaryJSON{
			Total: len(problems), ByKind: byKind,
			Errors: errCount, Warnings: warnCount,
		},
		ExitCode: exitCode,
	}
}

// renderValidateReport is the human (non-JSON) renderer — plain tabular
// output, not a port of Python's rich table (no byte-parity requirement for
// human mode, same as every other command here).
func renderValidateReport(cmd *cobra.Command, payload validatePayload) error {
	out := cmd.OutOrStdout()
	if _, err := fmt.Fprintf(out, "orch validate · project=%s\n", payload.Project.ID); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "%d error(s) · %d warning(s) · %d total\n",
		payload.Summary.Errors, payload.Summary.Warnings, payload.Summary.Total); err != nil {
		return err
	}
	if len(payload.Errors) > 0 {
		if err := renderValidateProblems(out, payload.Errors); err != nil {
			return err
		}
	}
	if len(payload.Advice) > 0 {
		return renderValidateAdvice(out, payload.Advice)
	}
	return nil
}

func renderValidateProblems(out io.Writer, problems []graph.Problem) error {
	w := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "SEVERITY\tKIND\tTASK\tFIELD\tMESSAGE"); err != nil {
		return err
	}
	for _, p := range problems {
		taskID := "—"
		if p.TaskID != nil {
			taskID = *p.TaskID
		}
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n",
			p.Severity, p.Kind, taskID, p.Field, p.Message); err != nil {
			return err
		}
	}
	return w.Flush()
}

func renderValidateAdvice(out io.Writer, advice []graph.Problem) error {
	if _, err := fmt.Fprintf(out, "%d advice (exit code unchanged)\n", len(advice)); err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 2, 2, ' ', 0)
	if _, err := fmt.Fprintln(w, "KIND\tTASK\tFIELD\tMESSAGE"); err != nil {
		return err
	}
	for _, p := range advice {
		if _, err := fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", p.Kind, *p.TaskID, p.Field, p.Message); err != nil {
			return err
		}
	}
	return w.Flush()
}

// strPtr is the address of a string — Problem.Remediation is a pointer so
// "no remediation" crosses the wire as `null`, matching Python; a Go string
// literal isn't addressable directly, so this is the ergonomic way to take
// its address at a call site.
func strPtr(s string) *string { return &s }
