package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/state"
)

// Why `orch wait` returned (WaitResult.Reason).
const (
	WaitAttention = "attention"
	WaitRunEnded  = "run_ended"
	WaitTimeout   = "timeout"
)

// The exit codes of `orch wait`. 1 and 2 are the CLI's usual errors.
const (
	WaitExitFinished  = 0
	WaitExitAttention = 3
	WaitExitEnded     = 4
	WaitExitTimeout   = 5
)

var (
	// ErrNeverRan is a project with no run to wait for.
	ErrNeverRan = errors.New("no run to wait for: this project never had one; start it with `orch run`")
	// ErrNoDatabase is a project nothing has run or changed yet.
	ErrNoDatabase = errors.New("the project has no database yet")
)

// OpenToWatch is Open for a reader that must not write: it opens only a
// database that Open would neither create nor migrate. ErrNoDatabase when
// there is none.
func OpenToWatch(ctx context.Context, paths config.Paths, cfg config.Config) (*Project, error) {
	path := paths.SQLitePath(cfg)
	version, known, err := state.SchemaAt(ctx, path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNoDatabase
	}
	if err != nil {
		return nil, err
	}
	// A newer one goes on to Open, which refuses it and says to upgrade.
	if version < known {
		return nil, fmt.Errorf("%s is at schema version %d, older than this orch's %d, and `orch wait` "+
			"changes nothing: run `orch status` once to upgrade it", path, version, known)
	}
	return OpenWith(ctx, paths, cfg)
}

// WaitOptions is what `orch wait` was asked.
type WaitOptions struct {
	// Since, when not zero, keeps only the attention items that began later;
	// one that nothing dates is ignored then.
	Since time.Time
	// Timeout is how long to wait in all, 0 for ever.
	Timeout time.Duration
	// Interval is how long between two readings.
	Interval time.Duration
	// Grace is how long to wait for a run when none is live at the start.
	Grace time.Duration
}

// WaitReading is one look at a project: its latest run (ReadRun) and what
// needs a person (ReadAttention).
type WaitReading struct {
	Run       *RunInfo
	Attention []AttentionItem
}

// WaitResult is how a wait ended, as `orch wait --json` prints it.
type WaitResult struct {
	Reason string `json:"reason"`
	// At is what to pass as the next --since: the last whole second this
	// result covers. A time in the database has no fraction, so the second of
	// the reading is still open and is left to the next wait.
	At             string         `json:"at"`
	Run            *RunWire       `json:"run"`
	NeedsAttention NeedsAttention `json:"needs_attention"`
	Exit           int            `json:"-"`
}

// Waiter decides when a wait is over. It reads nothing and asks for no time of
// its own: each look is handed the reading and the clock.
type Waiter struct {
	opts  WaitOptions
	began time.Time
	// firstRun is the latest run of the first reading; read says there was one.
	firstRun string
	read     bool
	sawLive  bool
}

// NewWaiter is a wait that begins at now.
func NewWaiter(opts WaitOptions, now time.Time) *Waiter {
	return &Waiter{opts: opts, began: now}
}

// Look decides over the reading taken at now, nil when the database could not
// be read yet. It returns the result, or how long to sleep before the next
// reading. The error is ErrNeverRan.
//
// What needs attention is looked at before the run's end. An item dated in the
// second of now waits for that second to be over (WaitResult.At).
func (w *Waiter) Look(reading *WaitReading, now time.Time) (*WaitResult, time.Duration, error) {
	var run *RunInfo
	var items []AttentionItem
	if reading != nil {
		run, items = reading.Run, reading.Attention
		if !w.read && run != nil {
			w.firstRun = run.RunID
		}
		w.read = true
	}
	waited := now.Sub(w.began)
	live := run != nil && (run.State == RunLive || run.OthersLive)
	w.sawLive = w.sawLive || live
	// No run has been seen at work, and the one `orch run &` starts may still
	// come: what the run before left of itself is not reported yet.
	starting := !w.sawLive && waited < w.opts.Grace && (run == nil || run.RunID == w.firstRun)

	var wake []AttentionItem
	open := false // an item of the second of now
	for _, item := range items {
		if item.Reason == AttentionBudgetWait || starting && item.Reason == AttentionRunDied {
			continue
		}
		if !w.opts.Since.IsZero() {
			if at, ok := ParseTS(item.Since); !ok || !at.After(w.opts.Since) {
				continue
			}
		}
		if item.Since == state.FormatTS(now) {
			open = true
			continue
		}
		wake = append(wake, item)
	}

	res := &WaitResult{At: state.FormatTS(now.Add(-time.Second)), NeedsAttention: CapAttention(wake)}
	if run != nil {
		wire := run.OnTheWire()
		res.Run = &wire
	}
	switch {
	case len(wake) > 0:
		res.Reason, res.Exit = WaitAttention, WaitExitAttention
		return res, 0, nil
	case !open && !starting && !live:
		if run == nil {
			return nil, 0, ErrNeverRan
		}
		res.Reason, res.Exit = WaitRunEnded, WaitExitEnded
		if run.State == RunFinished {
			res.Exit = WaitExitFinished
		}
		return res, 0, nil
	case w.opts.Timeout > 0 && waited >= w.opts.Timeout:
		res.Reason, res.Exit = WaitTimeout, WaitExitTimeout
		return res, 0, nil
	}

	sleep := w.opts.Interval
	if open {
		sleep = min(sleep, now.Truncate(time.Second).Add(time.Second).Sub(now))
	}
	if starting {
		sleep = min(sleep, w.opts.Grace-waited)
	}
	if w.opts.Timeout > 0 {
		sleep = min(sleep, w.opts.Timeout-waited)
	}
	return nil, sleep, nil
}
