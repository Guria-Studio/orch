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
	"net/http"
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

// Options say what this process is.
type Options struct {
	Version   string
	Component report.Component
	// Root and Config are the project it runs in, as --project-root and
	// --config say; both may be empty.
	Root, Config string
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
)

type process struct {
	dir      string // ~/.orch
	options  Options
	projects []project
	crash    *crashFile // nil when no report could leave at Start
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
	p.projects = []project{{Root: root, Config: o.Config}}
	p.collect()
	if _, ok := p.conditions(p.projects); ok {
		p.crash = openCrash(dir, header{Component: o.Component, Version: o.Version, Projects: p.projects})
	}
	mu.Lock()
	defer mu.Unlock()
	started = p
}

// conditions says whether this binary may now send a report about these
// projects.
func (p *process) conditions(projects []project) (telemetry.Conditions, bool) {
	release := update.IsRelease(p.options.Version)
	c := Current(release, false, nil)
	// The computer's own answer first: it is cheaper than reading configs,
	// and no project can turn a no into a yes.
	if ok, _ := telemetry.MaySend(c); !ok {
		return c, false
	}
	for _, pr := range projects {
		off := false
		paths, err := config.ResolvePaths(pr.Root, "", pr.Config)
		if err == nil {
			off, err = config.TelemetryOff(paths)
		}
		c = Current(release, off, err)
		if ok, _ := telemetry.MaySend(c); !ok {
			return c, false
		}
	}
	return c, true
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
	_, ok := p.conditions(projects)
	if !ok {
		return false
	}
	roots := make([]string, 0, 2*len(projects))
	for _, pr := range projects {
		roots = append(roots, pr.Root, pr.Config)
	}
	return report.Reporter{Dir: p.dir, Version: version, Projects: roots}.Queue(report.Permission(ok), f)
}

func (p *process) here(f report.Failure) bool {
	mu.Lock()
	projects := p.projects
	mu.Unlock()
	f.Component = p.options.Component
	return p.queue(p.options.Version, projects, f)
}

// Fail queues a failure that orch itself explains to the person, with nothing
// but its kind and code.
func Fail(kind report.Kind, code report.Code) {
	if p := get(); p != nil {
		p.here(report.Failure{Kind: kind, Code: code})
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
		sending.Go(p.flush)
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

// flush sends what is queued, at most once an hour and for at most 2s.
func (p *process) flush() {
	c, ok := p.conditions(nil)
	queued, err := filepath.Glob(filepath.Join(p.dir, telemetry.DataDir, telemetry.QueueDir, "*.json"))
	if !ok || err != nil || len(queued) == 0 {
		return
	}
	id, err := telemetry.InstallID()
	if err != nil {
		return
	}
	r := report.Reporter{Dir: p.dir, InstallID: id, Version: p.options.Version, Every: every, Transport: Transport}
	r.Flush(context.Background(), func(roots []string) report.Permission {
		var projects []project
		for i := 0; i+1 < len(roots); i += 2 {
			projects = append(projects, project{Root: roots[i], Config: roots[i+1]})
		}
		_, ok := p.conditions(projects)
		return report.Permission(ok)
	}, c.Endpoint())
}

// End closes what Start opened; send is whether this is a moment to send what
// waits. It must not be deferred: a deferred call runs while a panic unwinds,
// and would close the crash file before the runtime writes to it.
func End(send bool) {
	p := get()
	if p == nil {
		return
	}
	if send {
		p.flush()
	}
	sending.Wait()
	p.crash.close()
	mu.Lock()
	defer mu.Unlock()
	started = nil
}
