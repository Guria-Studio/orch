package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
			"What needs attention: a task blocked or asking a question, an agent stalled or\n" +
			"looping, a failing CI, a run that died with work left. Waiting for a budget\n" +
			"window does not.\n\n" +
			"An item stays until someone deals with it, so a second orch wait reports it\n" +
			"again at once. To be told only what is new, pass --since the \"at\" of the\n" +
			"last --json result:\n\n" +
			"  orch wait --json\n" +
			"  orch wait --json --since 2026-01-02T15:04:05Z\n\n" +
			"With --since, an item that nothing dates is ignored, and so is one dated\n" +
			"before that time even if it only needs attention now (a failing CI is dated\n" +
			"at the task's last move). The run's end is reported either way.\n\n" +
			"Exit codes:\n" +
			"  0    the run finished and nothing needs attention\n" +
			"  3    something needs attention\n" +
			"  4    the run ended otherwise: stopped, stuck, failed, died or ended\n" +
			"  5    --timeout passed\n" +
			"  1    error, or the project never had a run\n" +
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
			return runWait(cmd.Context(), cmd.OutOrStdout(), paths, res.Config, opts, asJSON)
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
func runWait(ctx context.Context, out io.Writer, paths config.Paths, cfg config.Config, opts project.WaitOptions, asJSON bool) error {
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
		var reading *project.WaitReading
		var openErr error
		if p == nil {
			p, openErr = project.OpenToWatch(ctx, paths, cfg)
		}
		now := waitNow()
		var err error
		switch {
		case p != nil:
			reading, err = readWait(ctx, p, now)
		case errors.Is(openErr, project.ErrNoDatabase):
			reading = &project.WaitReading{}
		}
		if ctx.Err() != nil {
			return interrupted
		}
		if err != nil {
			return err
		}

		res, sleep, err := waiter.Look(reading, now)
		if err != nil {
			// A database that could not be opened says more than "never ran".
			if openErr != nil && !errors.Is(openErr, project.ErrNoDatabase) {
				return openErr
			}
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

// readWait is one look at the project; tasks.json is read again each time.
func readWait(ctx context.Context, p *project.Project, now time.Time) (*project.WaitReading, error) {
	tasks, err := p.Tasks(ctx)
	if err != nil {
		return nil, err
	}
	run, err := project.ReadRun(ctx, p.Backend, p.Paths.StateDir())
	if err != nil {
		return nil, fmt.Errorf("read the latest run: %w", err)
	}
	items, err := project.ReadAttention(ctx, p.Backend, tasks, run, now)
	if err != nil {
		return nil, fmt.Errorf("read what needs attention: %w", err)
	}
	return &project.WaitReading{Run: run, Attention: items}, nil
}

// printWait writes res: the JSON object, or one line per item, or how the run
// ended, or "timeout".
func printWait(out io.Writer, res *project.WaitResult, asJSON bool) error {
	if asJSON {
		return printCompactJSON(out, res)
	}
	var err error
	switch res.Reason {
	case project.WaitAttention:
		for _, item := range res.NeedsAttention.Items {
			id := item.TaskID
			if id == "" {
				id = "run"
			}
			line := fmt.Sprintf("%s  %s", id, item.Reason)
			if item.Detail != "" {
				line += "  " + item.Detail
			}
			if _, err = fmt.Fprintln(out, line); err != nil {
				return err
			}
		}
		if more := res.NeedsAttention.Total - len(res.NeedsAttention.Items); more > 0 {
			_, err = fmt.Fprintf(out, "and %d more\n", more)
		}
	case project.WaitRunEnded:
		line := "run " + res.Run.Status
		if res.Run.EndReason != "" {
			line += " " + res.Run.EndReason
		}
		_, err = fmt.Fprintln(out, line)
	default:
		_, err = fmt.Fprintln(out, res.Reason)
	}
	return err
}
