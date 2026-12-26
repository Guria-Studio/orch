package main

import (
	"context"
	"encoding/base64"
	"strconv"
	"strings"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The run methods of Projects (arch 002, *Bound methods*, C10; FR-36..FR-38):
// start, stop and follow the `orch run` of a project on whichever host holds
// it. A remote root goes to its server's Orch, a local root to this Mac's
// (newLocalHost: this Mac's orch, run detached as the daemon runs it), so the
// run panel is the same for both.

// RunOutputEvent is the "run-output" event of AttachRunOutput: a piece of the
// run's log for Root, Data base64, starting at Offset in the log. Gap is how
// many bytes before Offset the host could not deliver (the log's tail is
// served from at most 1 MiB back), so the page knows the view is incomplete.
type RunOutputEvent struct {
	Root   string `json:"root"`
	Data   string `json:"data,omitempty"`
	Offset int64  `json:"offset"`
	Gap    int64  `json:"gap,omitempty"`
}

func init() { application.RegisterEvent[RunOutputEvent]("run-output") }

// runAttaches keeps the follow of each root, so a second AttachRunOutput on
// the same root replaces the first instead of duplicating its events.
type runAttaches struct {
	mu     sync.Mutex
	detach map[string]func()
}

func (a *runAttaches) swap(root string, detach func()) {
	a.mu.Lock()
	if a.detach == nil {
		a.detach = map[string]func(){}
	}
	old := a.detach[root]
	a.detach[root] = detach
	a.mu.Unlock()
	if old != nil {
		old()
	}
}

// runOrch is the Orch that serves root, and the path on its host.
func (p *Projects) runOrch(root string) (workspace.Orch, string, error) {
	h, path, remote, err := p.router.folder(root)
	if err != nil {
		return nil, "", err
	}
	if !remote {
		if p.router == nil || p.router.local == nil {
			return nil, "", badTarget(root)
		}
		h, path = p.router.local, root
	}
	o := h.Orch()
	if o == nil {
		return nil, "", badTarget(root)
	}
	return o, path, nil
}

// StartRun is bound: it starts `orch run` for the project at root on its host
// and answers the run's state (FR-36). A project whose files name commands the
// person has not allowed is refused with run.untrusted_commands, which the
// window asks about (runtrust.go). opts limits the run (F31.2); a host too old
// for them answers run.options_unsupported and starts nothing.
func (p *Projects) StartRun(root string, opts workspace.RunOptions) (workspace.RunState, error) {
	o, path, err := p.runOrch(root)
	if err != nil {
		return workspace.RunState{}, err
	}
	st, err := o.RunStartWith(workspace.WithTrustedRun(callCtx(), p.trustedRun(root)), path, opts)
	err = p.askedRun(root, err)
	if !strings.HasPrefix(root, remotePrefix) {
		// This Mac's run, started now or found going: keep the Mac awake
		// for it when the person asked (keepawake.go).
		if err == nil && st.Running {
			p.keepAwakeFor(st.PID)
		} else if code, params := workspace.CodeOf(err); code == "run.already_running" {
			pid, _ := strconv.Atoi(params["pid"])
			p.keepAwakeFor(pid)
		}
	}
	return st, err
}

// StopRun is bound: it asks the run of root to drain, or with now to stop at
// once, and answers its state (FR-38).
func (p *Projects) StopRun(root string, now bool) (workspace.RunState, error) {
	o, path, err := p.runOrch(root)
	if err != nil {
		return workspace.RunState{}, err
	}
	return o.RunStop(callCtx(), path, now)
}

// AttachRunOutput is bound: it follows root's run log from offset from, which
// the page keeps from the last event it got (0 the first time), and emits
// "run-output" events until the next attach for root replaces it (FR-37).
func (p *Projects) AttachRunOutput(root string, from int64) error {
	o, path, err := p.runOrch(root)
	if err != nil {
		return err
	}
	detach, err := o.RunAttach(context.Background(), path, from, func(c workspace.OutChunk) {
		if p.emit == nil {
			return
		}
		p.emit("run-output", RunOutputEvent{
			Root:   root,
			Data:   base64.StdEncoding.EncodeToString(c.Data),
			Offset: c.Offset,
			Gap:    c.Gap,
		})
	})
	if err != nil {
		return err
	}
	p.attaches.swap(root, detach)
	return nil
}
