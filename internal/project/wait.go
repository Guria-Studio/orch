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
		return nil, &OlderSchemaError{Path: path, Version: version, Known: known}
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

// OlderSchemaError is OpenToWatch's refusal of a database that Open would
// migrate.
type OlderSchemaError struct {
	Path           string
	Version, Known int
}

func (e *OlderSchemaError) Error() string {
	return fmt.Sprintf("%s is at schema version %d, older than this orch's %d, and `orch wait` changes nothing",
		e.Path, e.Version, e.Known)
}

// IsNewerSchema says err is Open's refusal of a database a newer orch
// migrated: no later reading will go better.
func IsNewerSchema(err error) bool {
	var newer *state.NewerSchemaError
	return errors.As(err, &newer)
}

// waitMaxFailures is how many failed readings in a row end a wait.
const waitMaxFailures = 5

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
	// failures is how many readings in a row have failed.
	failures int
}

// NewWaiter is a wait that begins at now.
func NewWaiter(opts WaitOptions, now time.Time) *Waiter {
	return &Waiter{opts: opts, began: now}
}

// Failed counts a reading that failed with err at now. It returns how long to
// sleep before the next one, or err when the wait is over: after
// waitMaxFailures in a row, or when the timeout has come, since a project that
// cannot be read is not one that was waited for.
func (w *Waiter) Failed(err error, now time.Time) (time.Duration, error) {
	w.failures++
	waited := now.Sub(w.began)
	if w.failures >= waitMaxFailures || w.opts.Timeout > 0 && waited >= w.opts.Timeout {
		return 0, err
	}
	sleep := w.opts.Interval
	if w.opts.Timeout > 0 {
		sleep = min(sleep, w.opts.Timeout-waited)
	}
	return sleep, nil
}

// Look decides over the reading taken at now. It returns the result, or how
// long to sleep before the next reading. The error is ErrNeverRan.
//
// While the run is live, what needs attention wakes the wait, and --since
// drops what it has been told. Once the run is over everything that needs
// attention is listed, --since or not, and the exit is 0 only when there is
// nothing: the caller stops calling then, so it cannot loop. An item dated in
// the second of now waits for that second to be over (WaitResult.At).
func (w *Waiter) Look(reading WaitReading, now time.Time) (*WaitResult, time.Duration, error) {
	w.failures = 0
	run := reading.Run
	if !w.read && run != nil {
		w.firstRun = run.RunID
	}
	w.read = true
	waited := now.Sub(w.began)
	live := run != nil && (run.State == RunLive || run.OthersLive)
	w.sawLive = w.sawLive || live
	// No run has been seen at work, and the one `orch run &` starts may still
	// come: what the run before left of itself is not reported yet.
	starting := !w.sawLive && waited < w.opts.Grace && (run == nil || run.RunID == w.firstRun)
	ended := !live && !starting

	var wake, all []AttentionItem
	open := false // a new item of the second of now
	second := state.FormatTS(now)
	for _, item := range reading.Attention {
		if item.Reason == AttentionBudgetWait || starting && item.Reason == AttentionRunDied {
			continue
		}
		isNew := true
		if !w.opts.Since.IsZero() {
			// One dated after now was written before the clock went back, and
			// would be later than every --since until the clock caught up.
			at, ok := ParseTS(item.Since)
			isNew = ok && at.After(w.opts.Since) && item.Since <= second
		}
		if item.Since == second {
			open = open || isNew
			continue
		}
		all = append(all, item)
		if isNew {
			wake = append(wake, item)
		}
	}

	res := &WaitResult{At: state.FormatTS(now.Add(-time.Second))}
	if run != nil {
		wire := run.OnTheWire()
		res.Run = &wire
	}
	listed := wake
	if ended {
		listed = all
	}
	res.NeedsAttention = CapAttention(listed)
	switch {
	case len(wake) > 0:
		res.Reason, res.Exit = WaitAttention, WaitExitAttention
		return res, 0, nil
	case !open && ended:
		if run == nil {
			return nil, 0, ErrNeverRan
		}
		res.Reason, res.Exit = WaitRunEnded, WaitExitEnded
		if run.State == RunFinished && len(all) == 0 {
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
