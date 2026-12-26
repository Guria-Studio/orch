package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
)

// waitMinInterval keeps `orch wait` from spinning.
const waitMinInterval = 100 * time.Millisecond

// The clock of `orch wait`; a test replaces it. waitSleep reports false when
// ctx ended first.
var (
	waitNow   = time.Now
	waitSleep = func(ctx context.Context, d time.Duration) bool {
		t := time.NewTimer(d)
		defer t.Stop()
		select {
		case <-ctx.Done():
			return false
		case <-t.C:
			return true
		}
	}
)

func newWaitCmd(flags *projectFlags) *cobra.Command {
	var opts project.WaitOptions
	var since string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "wait",
		Short: "Wait until the run needs attention or ends, then say which",
		Long: "Wait until something needs attention or the run ends, print it and exit. It\n" +
			"writes nothing to the project and prints nothing while it waits, so whoever\n" +
			"supervises a run does not have to poll: start the run, call orch wait, act on\n" +
			"its exit code and call it again.\n\n" +
			"What needs attention: a task blocked or asking a question, a model server\n" +
			"that is down, an agent stalled or looping, a failing CI, a run that died with\n" +
			"work left. Waiting for a budget window does not.\n\n" +
			"An item stays until someone deals with it, so a second orch wait reports it\n" +
			"again at once. To be told only what is new, pass --since the \"at\" of the\n" +
			"last --json result:\n\n" +
			"  orch wait --json\n" +
			"  orch wait --json --since 2026-01-02T15:04:05Z\n\n" +
			"While the run is live, --since ignores an item that nothing dates, and one\n" +
			"dated before that time even if it only needs attention now (a failing CI is\n" +
			"dated at the task's last move). Once the run is over, everything that still\n" +
			"needs attention is listed, --since or not: exit 0 means there is nothing.\n\n" +
			"Exit codes:\n" +
			"  0    the run finished and nothing needs attention\n" +
			"  3    something (new, with --since) needs attention\n" +
			"  4    the run is over and did not finish (stopped, stuck, failed, died or\n" +
			"       ended), or it did and something still needs attention\n" +
			"  5    --timeout passed\n" +
			"  1    error (a project that cannot be read, five times in a row), or the\n" +
			"       project never had a run\n" +
			"  2    not an orch project\n" +
			"  130  interrupted (Ctrl-C or SIGTERM)",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			paths, err := resolveAndValidate(flags)
			if err != nil {
				return withExitCode(2, err)
			}
			res, err := config.Load(paths.ConfigYAML, paths.Root)
			if err != nil {
				return fmt.Errorf("config load failed: %w", err)
			}
			if since != "" {
				at, ok := project.ParseTS(since)
				if !ok {
					return fmt.Errorf("--since %q is not an RFC 3339 time, like 2026-01-02T15:04:05Z", since)
				}
				opts.Since = at
			}
			switch {
			case opts.Timeout < 0 || opts.Grace < 0:
				return errors.New("--timeout and --grace cannot be negative")
			case opts.Interval < waitMinInterval:
				return fmt.Errorf("--interval cannot be under %s", waitMinInterval)
			}
			return runWait(cmd.Context(), cmd.OutOrStdout(), flags, paths, res.Config, opts, asJSON)
		},
	}
	cmd.Flags().DurationVar(&opts.Timeout, "timeout", 0, "Give up after this long; 0 waits for ever")
	cmd.Flags().StringVar(&since, "since", "",
		"Only what began to need attention after this RFC 3339 time: the \"at\" of the last --json result")
	cmd.Flags().DurationVar(&opts.Interval, "interval", 10*time.Second, "How often to read the project")
	cmd.Flags().DurationVar(&opts.Grace, "grace", 15*time.Second,
		"With no live run at the start, how long to wait for one (for `orch run &` then `orch wait`)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print one JSON object: reason, at, run, needs_attention")
	return cmd
}

// runWait reads the project until project.Waiter says the wait is over.
func runWait(ctx context.Context, out io.Writer, flags *projectFlags, paths config.Paths, cfg config.Config, opts project.WaitOptions, asJSON bool) error {
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	interrupted := withSilentExitCode(130)

	var p *project.Project
	defer func() {
		if p != nil {
			_ = p.Close()
		}
	}()
	waiter := project.NewWaiter(opts, waitNow())
	for {
		var reading project.WaitReading
		var err error
		if p == nil {
			p, err = project.OpenToWatch(ctx, paths, cfg)
			if errors.Is(err, project.ErrNoDatabase) {
				err = nil // nothing ran: an empty reading
			}
		}
		now := waitNow()
		if p != nil && err == nil {
			reading, err = readWait(ctx, p, now)
		}
		if ctx.Err() != nil {
			return interrupted
		}

		var res *project.WaitResult
		var sleep time.Duration
		var old *project.OlderSchemaError
		switch {
		case project.IsNewerSchema(err):
			return err
		case errors.As(err, &old):
			sleep, err = waiter.Failed(fmt.Errorf("%w: run `%s` once to upgrade it; "+
				"a live run of an older orch has to end first", err, upgradeCommand(flags)), now)
		case err != nil:
			sleep, err = waiter.Failed(err, now)
		default:
			res, sleep, err = waiter.Look(reading, now)
		}
		if err != nil {
			return err
		}
		if res != nil {
			if err := printWait(out, res, asJSON); err != nil {
				return err
			}
			if res.Exit != project.WaitExitFinished {
				return withSilentExitCode(res.Exit)
			}
			return nil
		}
		if !waitSleep(ctx, sleep) {
			return interrupted
		}
	}
}

// shellPlain is a word a shell takes as it is.
var shellPlain = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// upgradeCommand is the `orch status` for the project the flags name.
func upgradeCommand(f *projectFlags) string {
	cmd := "orch status"
	for _, flag := range [][2]string{{"--project-root", f.root}, {"--project-id", f.id}, {"--config", f.configPath}} {
		name, value := flag[0], flag[1]
		if value == "" {
			continue
		}
		if !shellPlain.MatchString(value) {
			value = "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
		}
		cmd += " " + name + " " + value
	}
	return cmd
}

// readWait is one look at the project; tasks.json is read again each time.
func readWait(ctx context.Context, p *project.Project, now time.Time) (project.WaitReading, error) {
	var out project.WaitReading
	tasks, err := p.Tasks(ctx)
	if err != nil {
		return out, err
	}
	if out.Run, err = project.ReadRun(ctx, p.Backend, p.Paths.StateDir()); err != nil {
		return out, fmt.Errorf("read the latest run: %w", err)
	}
	if out.Attention, err = project.ReadAttention(ctx, p.Backend, tasks, out.Run, now); err != nil {
		return out, fmt.Errorf("read what needs attention: %w", err)
	}
	return out, nil
}

// printWait writes res: the JSON object, or one line per item, or how the run
// ended, or "timeout".
func printWait(out io.Writer, res *project.WaitResult, asJSON bool) error {
	if asJSON {
		return printCompactJSON(out, res)
	}
	switch res.Reason {
	case project.WaitAttention:
		return printWaitItems(out, res.NeedsAttention)
	case project.WaitRunEnded:
		line := "run " + res.Run.Status
		if res.Run.EndReason != "" {
			line += " " + res.Run.EndReason
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
		return printWaitItems(out, res.NeedsAttention)
	}
	_, err := fmt.Fprintln(out, res.Reason)
	return err
}

// printWaitItems writes one line per item.
func printWaitItems(out io.Writer, n project.NeedsAttention) error {
	for _, item := range n.Items {
		id := item.TaskID
		if id == "" {
			id = "run"
		}
		line := fmt.Sprintf("%s  %s", id, item.Reason)
		if item.Detail != "" {
			line += "  " + item.Detail
		}
		if _, err := fmt.Fprintln(out, line); err != nil {
			return err
		}
	}
	if more := n.Total - len(n.Items); more > 0 {
		_, err := fmt.Fprintf(out, "and %d more\n", more)
		return err
	}
	return nil
}
