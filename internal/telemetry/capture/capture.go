// Package capture is where orch's failures become error reports. It is the one
// way from a failure to internal/telemetry/report, so the person's permission
// (telemetry.MaySend) is asked on every path: before a crash file exists,
// before a report is queued and again just before it is sent.
//
// Everything here is silent: it prints nothing, returns no error and changes
// no exit code. A process that never called Start reports nothing.
package capture

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/update"
)

// Current and Transport are choice.Current and the default transport, swapped
// by tests: a test binary may not report, and reaches no collector.
var (
	Current   = choice.Current
	Transport http.RoundTripper
)

// every is the least time between two sends from one computer.
const every = time.Hour

// How long Options.Connected may take: a command's start, which agents and
// hooks must not feel, and any later decision.
const (
	startWait = 100 * time.Millisecond
	askWait   = 500 * time.Millisecond
)

// Options say what this process is.
type Options struct {
	Version   string
	Component report.Component
	// Root and Config are the project it runs in, as --project-root and
	// --config say; both may be empty.
	Root, Config string
	// Connected, when set, adds to this computer's answer what the computers
	// connected to it said, waiting at most wait. One decision calls it once.
	Connected func(c telemetry.Conditions, wait time.Duration) telemetry.Conditions
	// NoProject is a process that is no project's, such as the desktop app:
	// only the computer's answer counts.
	NoProject bool
}

// project is one whose telemetry.enabled: false holds for a report.
type project struct {
	Root   string `json:"root"`
	Config string `json:"config,omitempty"`
}

var (
	mu      sync.Mutex
	started *process // nil: nothing is reported
	sending sync.WaitGroup
	arming  sync.Mutex // one Arm at a time
)

type process struct {
	dir      string // ~/.orch
	options  Options
	projects []project
	source   func() telemetry.Conditions // nil: this computer's answer
	// atStart, while Start runs, is the one answer it asks for.
	atStart func() telemetry.Conditions
	crash   *crashFile // nil while not armed
	ending  bool
}

// Start begins for this process: what earlier ones left of a crash becomes a
// report or is deleted, and, when a report could leave, this one's crash will
// be written down.
func Start(o Options) {
	dir, err := approvals.Dir()
	if err != nil {
		return
	}
	p := &process{dir: dir, options: o}
	root := o.Root
	if paths, err := config.ResolvePaths(o.Root, "", o.Config); err == nil {
		root = paths.Root
	}
	if !o.NoProject {
		p.projects = []project{{Root: root, Config: o.Config}}
	}
	mu.Lock()
	p.atStart = sync.OnceValue(func() telemetry.Conditions { return p.computers(startWait) })
	started = p
	mu.Unlock()
	Arm()
	mu.Lock()
	p.atStart = nil
	mu.Unlock()
}

// Use takes f as the answer to whether a report may leave, in place of this
// computer's. It is asked every time, so what it says may change; call Arm
// when it does. What a project turns off stays off.
func Use(f func() telemetry.Conditions) {
	mu.Lock()
	defer mu.Unlock()
	if started != nil {
		started.source = f
	}
}

// Arm reads the crashes that are waiting and has this process's crash written
// down when a report may leave; when it may not, the file goes. It may be
// called at any time, any number of times.
func Arm() {
	arming.Lock()
	defer arming.Unlock()
	p := get()
	if p == nil {
		return
	}
	p.collect()
	mu.Lock()
	armed, projects := p.crash != nil, p.projects
	mu.Unlock()
	if _, reason := p.conditions(projects); reason != "" {
		mu.Lock()
		defer mu.Unlock()
		p.crash.close()
		p.crash = nil
		return
	}
	if armed {
		return
	}
	// Under the lock Serves takes, so that no project is left out of the file.
	mu.Lock()
	defer mu.Unlock()
	p.crash = openCrash(p.dir, header{Component: p.options.Component, Version: p.options.Version, Projects: p.projects})
}

// conditions says whether this binary may now send a report about these
// projects: the reason is "" when it may.
func (p *process) conditions(projects []project) (telemetry.Conditions, telemetry.Reason) {
	// The computer's own answer first: it is cheaper than reading configs,
	// and no project can turn a no into a yes.
	base := p.ask()
	c := base
	_, reason := telemetry.MaySend(c)
	for i := 0; reason == "" && i < len(projects); i++ {
		c = with(base, projects[i])
		_, reason = telemetry.MaySend(c)
	}
	return c, reason
}

// ask is the one place the permission comes from: the source Use gave, or this
// computer's answer.
func (p *process) ask() telemetry.Conditions {
	mu.Lock()
	source, atStart := p.source, p.atStart
	mu.Unlock()
	switch {
	case source != nil:
		return source()
	case atStart != nil:
		return atStart()
	}
	return p.computers(askWait)
}

// computers is Current's answer with what Options.Connected adds to it.
func (p *process) computers(wait time.Duration) telemetry.Conditions {
	c := Current(update.IsRelease(p.options.Version), false, nil)
	if p.options.Connected != nil {
		c = p.options.Connected(c, wait)
	}
	return c
}

// with is c with what pr's config turns off.
func with(c telemetry.Conditions, pr project) telemetry.Conditions {
	paths, err := config.ResolvePaths(pr.Root, "", pr.Config)
	var off bool
	if err == nil {
		off, err = config.TelemetryOff(paths)
	}
	c.ProjectOff, c.ProjectErr = c.ProjectOff || off, errors.Join(c.ProjectErr, err)
	return c
}

func get() *process {
	mu.Lock()
	defer mu.Unlock()
	return started
}

// Serves adds projects this process works on: a portfolio's, or a daemon's.
// A failure here is then reported only if none of them turns reports off.
func Serves(roots ...string) {
	mu.Lock()
	defer mu.Unlock()
	if started == nil {
		return
	}
	var added []project
	for _, root := range roots {
		if abs, err := filepath.Abs(root); err == nil {
			pr := project{Root: abs}
			if !slices.Contains(started.projects, pr) {
				added = append(added, pr)
			}
		}
	}
	if len(added) == 0 {
		return
	}
	// A new slice: a report being queued keeps the one it has.
	started.projects = append(slices.Clip(started.projects), added...)
	started.crash.add(header{Projects: added})
}

// queue keeps a report of f, about projects, if one may leave. version is the
// orch that failed.
func (p *process) queue(version string, projects []project, f report.Failure) bool {
	if _, reason := p.conditions(projects); reason != "" {
		return false
	}
	roots := make([]string, 0, 2*len(projects))
	for _, pr := range projects {
		roots = append(roots, pr.Root, pr.Config)
	}
	return report.Reporter{Dir: p.dir, Version: version, Projects: roots, Still: p.notRefused}.Queue(true, f)
}

// notRefused is the last look, with the queue held: whether a no came since the
// permission was asked. It reads this computer's files and asks the daemon
// again, briefly (or asks Use's source). A no the daemon hears later waits for
// the queue before it deletes what is in it.
func (p *process) notRefused() report.Permission {
	mu.Lock()
	source := p.source
	mu.Unlock()
	var c telemetry.Conditions
	if source != nil {
		c = source()
	} else {
		c = p.computers(startWait)
	}
	return report.Permission(c.Answer() != telemetry.AnswerNo && !c.ConnectedOff && !c.ConnectedSilent)
}

func (p *process) here(f report.Failure) bool {
	mu.Lock()
	projects := p.projects
	mu.Unlock()
	if f.Component == 0 {
		f.Component = p.options.Component
	}
	return p.queue(p.options.Version, projects, f)
}

// Offline says err is the network's: a request that got no answer or lost it,
// which is the person's situation and not a failure of orch's.
func Offline(err error) bool {
	// Not net.Error: a disk's syscall.Errno is one too.
	var (
		request *url.Error
		network *net.OpError
	)
	return errors.As(err, &request) || errors.As(err, &network) ||
		errors.Is(err, context.DeadlineExceeded) || errors.Is(err, io.ErrUnexpectedEOF)
}

// Fail queues a failure that orch itself explains to the person, with nothing
// but its kind and code.
func Fail(kind report.Kind, code report.Code) {
	if p := get(); p != nil {
		p.here(report.Failure{Kind: kind, Code: code})
	}
}

// Report queues a failure this process knows of, its own component unless f
// names another.
func Report(f report.Failure) {
	if p := get(); p != nil {
		p.here(f)
	}
}

// Panic queues a recovered panic. It must be called from the deferred function
// that recovered it, for the stack to start where it happened. A process that
// goes on for weeks has no command's end to send at, so it sends from here.
func Panic(v any) {
	p := get()
	if p == nil {
		return
	}
	if p.here(report.Failure{Kind: report.PanicKind(v), Stack: report.Callers()}) {
		Send()
	}
}

// HTTP reports a panic in h and lets it go on to the server, which answers it
// as it always did.
func HTTP(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v != http.ErrAbortHandler {
					Panic(v)
				}
				panic(v)
			}
		}()
		h.ServeHTTP(w, r)
	})
}

// Send sends what waits, in the background: at most once an hour and for at
// most 2s, and only what may leave. It is for a process that goes on for weeks
// and has no command's end to send at, such as a server's daemon or the app;
// End waits for it.
func Send() {
	mu.Lock()
	defer mu.Unlock()
	if started != nil && !started.ending {
		sending.Go(started.flush)
	}
}

// flush sends what is queued, at most once an hour and for at most 2s.
func (p *process) flush() {
	// Nothing waiting asks nobody anything.
	queued, err := filepath.Glob(filepath.Join(p.dir, telemetry.DataDir, telemetry.QueueDir, "*.json"))
	if err != nil || len(queued) == 0 {
		return
	}
	// This process's own projects count too: one that turns reports off sends
	// nothing, whosever reports are waiting.
	mu.Lock()
	own := p.projects
	mu.Unlock()
	c, reason := p.conditions(own)
	if reason != "" {
		return
	}
	id, ok := report.InstallID(p.dir, p.notRefused)
	if !ok {
		return
	}
	r := report.Reporter{Dir: p.dir, InstallID: id, Version: p.options.Version, Every: every, Transport: Transport}
	r.Flush(context.Background(), func(roots []string) report.Permission {
		var projects []project
		for i := 0; i+1 < len(roots); i += 2 {
			projects = append(projects, project{Root: roots[i], Config: roots[i+1]})
		}
		_, reason := p.conditions(slices.Concat(own, projects))
		return reason == ""
	}, c.Endpoint())
}

// End closes what Start opened. send is whether this is a moment to send what
// waits; without it nothing is waited for, a send still going behind neither.
// No Send starts once End has begun. It must not be deferred: a deferred call
// runs while a panic unwinds, and would close the crash file before the runtime
// writes to it.
func End(send bool) {
	p := get()
	if p == nil {
		return
	}
	mu.Lock()
	p.ending = true
	mu.Unlock()
	if send {
		p.flush()
		sending.Wait()
	}
	arming.Lock()
	defer arming.Unlock()
	mu.Lock()
	defer mu.Unlock()
	p.crash.close()
	started = nil
}
