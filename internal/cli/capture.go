package cli

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/preflight"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/update"
)

// What orch reports of its own failures: crashes and recovered panics (see
// internal/telemetry/capture), a run that cannot start and an upgrade that
// fails. A person's own mistake that orch explains is not one: a bad flag, no
// project, no tasks yet, another run holding the project, GitHub's request
// limit, no network for an upgrade, a binary they may not write.

// uncaptured are the commands this package stays out of: sandbox-exec becomes
// the agent's CLI, telemetry changes what it would act on, and the rest only
// print help.
var uncaptured = map[string]bool{
	"sandbox-exec": true, "telemetry": true, "completion": true, "help": true,
	"__complete": true, "__completeNoDesc": true,
}

// startCapture is called before a command runs, and what it returns after. It
// must not be deferred (capture.End).
func startCapture(root *cobra.Command, version string, args []string) func(matched *cobra.Command) {
	o, ok := captureOptions(root, version, args)
	if !ok {
		return func(*cobra.Command) {}
	}
	capture.Start(o)
	return func(matched *cobra.Command) {
		capture.End(sendNow(matched, isTerminal(os.Stderr)))
	}
}

// captureOptions says what this process is, ok false for a command capture
// stays out of.
func captureOptions(root *cobra.Command, version string, args []string) (o capture.Options, ok bool) {
	name := ""
	if len(args) > 0 {
		name = args[0]
	}
	if cmd, _, err := root.Find(args); err == nil && cmd != root {
		name = strings.TrimPrefix(cmd.CommandPath(), root.Name()+" ")
	}
	top, _, _ := strings.Cut(name, " ")
	if uncaptured[top] {
		return o, false
	}
	o = capture.Options{Version: version, Component: report.CLI}
	switch {
	case top == "dashboard":
		o.Component = report.Dashboard
	case name == "workspace serve":
		o.Component = report.Server
	}
	// The project, before cobra has read the flags: the crash file is opened
	// for it.
	f := pflag.NewFlagSet("capture", pflag.ContinueOnError)
	f.ParseErrorsAllowlist.UnknownFlags = true
	f.SetOutput(io.Discard)
	f.StringVar(&o.Root, "project-root", "", "")
	f.StringVar(&o.Config, "config", "", "")
	_ = f.Parse(args) // cobra says what is wrong with them
	// On a server the computers connected to its daemon have a say. The daemon
	// holds their answers itself (daemon.New).
	if o.Component != report.Server {
		o.Connected = withConnected
	}
	return o, true
}

// sendNow is whether this is a moment to send what waits: a command a person
// is reading at a terminal. What prints for a machine, runs in a hook or was
// started by orch never waits for the network.
func sendNow(matched *cobra.Command, stderrIsTerminal bool) bool {
	return personIsReading(matched, stderrIsTerminal) && !startedByOrch()
}

// errConfigLoad is loadProjectConfig's config that does not load.
var errConfigLoad = errors.New("config load failed")

// noTasksCode tells a tasks.json that does not load, which is reported, from
// one that is missing or holds no task yet.
func noTasksCode(paths config.Paths) (report.Code, bool) {
	_, err := project.Definitions(paths.TasksJSON())
	return report.Tasks, err != nil && !errors.Is(err, fs.ErrNotExist)
}

// startCode is why engine.FromProject or Start refused, ok false when it is
// not a reason to report.
func startCode(err error) (report.Code, bool) {
	var (
		cycle   *engine.CycleError
		missing *engine.MissingDepError
		base    *engine.BaseProblemError
	)
	switch {
	case errors.As(err, &cycle), errors.As(err, &missing):
		return report.Tasks, true
	case errors.As(err, &base):
		return report.Git, true
	case errors.Is(err, engine.ErrBootstrap), errors.Is(err, engine.ErrStartRun):
		return report.Database, true
	case errors.Is(err, engine.ErrAutoPRNeedsWorktree):
		return report.Config, true
	}
	return report.OtherCode, false
}

// reportProblems reports what preflight found that orch cannot work without.
func reportProblems(problems []preflight.Problem) {
	if slices.ContainsFunc(problems, func(p preflight.Problem) bool { return p.Code == preflight.CodeProgramMissing }) {
		capture.Fail(report.StartFailed, report.MissingAgent)
	}
}

// upgradeFailed reports the step of `orch upgrade` that failed. No network, a
// request limit, a cancelled command and a binary this user may not write are
// not orch's failures.
func upgradeFailed(step report.Kind, err error) {
	var limit *update.RateLimitError
	code := report.OtherCode
	switch {
	case errors.As(err, &limit), errors.Is(err, context.Canceled), capture.Offline(err):
		return
	case step == report.UpdateReplace:
		if errors.Is(err, fs.ErrPermission) {
			return
		}
		code = report.Disk
	case errors.Is(err, update.ErrVerify):
		step, code = report.UpdateVerify, report.Checksum
	}
	capture.Fail(step, code)
}
