package main

import (
	"context"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/appcapture"
)

// The window's side of the in-app update: the bound Updates service and the
// wiring of appupdate.Manager, which decides what is downloaded, what is
// ready and when the helper is started (docs/arch/008-desktop-auto-update.md).

// updateStopLimit is how long quitting waits for a download to stop.
const updateStopLimit = 2 * time.Second

// UpdateStatus is what the window shows about updates, and the "update" event.
type UpdateStatus struct {
	DesktopUpdate
	// Phase is idle, unavailable, downloading, verifying, ready, restarting
	// or error, and Version the one downloading or ready.
	Phase   string `json:"phase"`
	Percent int    `json:"percent,omitempty"`
	Version string `json:"version,omitempty"`
	// AtQuit says that quitting installs the ready version; with the download
	// switch off, only after the person chose it.
	AtQuit bool `json:"atQuit,omitempty"`
	// Reason is a code, and Needs the macOS version wanted when it is
	// "system".
	Reason string `json:"reason,omitempty"`
	Needs  string `json:"needs,omitempty"`
	// System is this Mac's macOS version, given with a Needs.
	System string `json:"system,omitempty"`
	// UpdatedTo is this version, on the first start after an update.
	UpdatedTo string `json:"updatedTo,omitempty"`
	// Failed is the last install that did not happen.
	Failed *UpdateFailure `json:"failed,omitempty"`
}

// UpdateFailure is why a version was not installed.
type UpdateFailure struct {
	Version string `json:"version"`
	Reason  string `json:"reason"`
	Needs   string `json:"needs,omitempty"`
}

// ServerImpact is a server with sessions this app knows of.
type ServerImpact struct {
	Name     string `json:"name"`
	Sessions int    `json:"sessions"`
}

// RestartImpact is what restarting would interrupt.
type RestartImpact struct {
	Terminals     int `json:"terminals"`
	Conversations int `json:"conversations"`
	Busy          int `json:"busy"`
	Links         int `json:"links"`
	Unsaved       int `json:"unsaved"`
	// Lost are the unsaved files with no copy of their last text.
	Lost    []UnsavedFile  `json:"lost"`
	Servers []ServerImpact `json:"servers"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[UpdateStatus]("update") }

// Updates is bound.
type Updates struct {
	checker   *updateChecker
	manager   *appupdate.Manager
	current   string
	projects  *Projects
	terminals *Terminals
	chat      *ChatService
	shares    *Tunnels
	drafts    *Drafts
	// emit and restart are main()'s: they need the application.
	emit    func(name string, data any)
	restart func()
}

// newUpdates joins the manager to this app. It touches nothing: main() calls
// manager.Start once the app is the only one running.
func newUpdates(checker *updateChecker, current string, projects *Projects, terminals *Terminals, chat *ChatService, shares *Tunnels, drafts *Drafts) *Updates {
	u := &Updates{checker: checker, current: current, projects: projects, terminals: terminals, chat: chat, shares: shares, drafts: drafts,
		emit: func(string, any) {}, restart: func() {}}
	bundle := ""
	if exe, err := os.Executable(); err == nil {
		bundle = appupdate.Bundle(exe)
	}
	verify := newVerifier(runTool, bundle)
	stage := &stager{store: checker.store(), current: current, dev: checker.dev, verify: verify, run: runTool}
	u.manager = &appupdate.Manager{
		Store: checker.store(), Current: current, Now: checker.clock,
		Disabled: func() string { return checker.disabled(current) },
		Switches: func() (bool, bool) {
			p := projects.Prefs()
			return p.UpdateCheckOff, p.UpdateDownloadOff
		},
		Ineligible: func(ctx context.Context) string {
			return eligibility(locationFacts(ctx, runTool, current, checker.dev, false))
		},
		NoRoom: func(size int64) bool {
			beside, err := besideApp()
			if err != nil {
				return true
			}
			dir, err := checker.store().Dir()
			if err != nil {
				return true
			}
			return appupdate.RoomFor(appupdate.FreeBytes, size, beside, dir) != nil
		},
		System: func(ctx context.Context) string {
			v, err := appupdate.SystemVersion(ctx, runTool)
			if err != nil {
				log.Printf("orch-desktop: update: %v", err)
			}
			return v
		},
		Fetch: stage.Fetch, Kept: stage.Ready, Verify: verify, Discard: stage.Discard,
		Spawn:   spawnUpdateHelper,
		Changed: func() { u.emit("update", u.Status()) },
		Report:  appcapture.BuildFailed,
	}
	return u
}

func (u *Updates) status(d DesktopUpdate) UpdateStatus {
	p := u.manager.Progress()
	out := UpdateStatus{DesktopUpdate: d, Phase: p.Phase, Percent: p.Percent, Version: p.Version,
		Reason: p.Reason, Needs: p.Needs, UpdatedTo: p.UpdatedTo, AtQuit: p.AtQuit, System: p.System}
	if f := p.Failed; f != nil {
		out.Failed = &UpdateFailure{Version: f.Version, Reason: f.Reason, Needs: f.Needs}
	}
	return out
}

// Status is bound: where updates stand, from what is kept: no request.
func (u *Updates) Status() UpdateStatus {
	return u.status(u.checker.answer(u.current, u.projects.Prefs().UpdateCheckOff))
}

// CheckNow is bound: Settings' Check now, which asks even when the daily check
// is off (the person pressed it).
func (u *Updates) CheckNow() UpdateStatus {
	d := u.checker.checkNow(callCtx(), u.current)
	return u.status(d)
}

// Download is bound: the person asks for the release already known.
func (u *Updates) Download() { u.manager.Download(callCtx()) }

// Cancel is bound.
func (u *Updates) Cancel() { u.manager.Cancel() }

// InstallAtQuit is bound: with the download switch off, whether quitting
// installs the ready version.
func (u *Updates) InstallAtQuit(on bool) { u.manager.InstallAtQuit(on) }

// RestartNow is bound: installs the ready update and opens the app again. The
// page has asked the person, showing Impact.
func (u *Updates) RestartNow() error {
	if err := u.manager.Restart(); err != nil {
		return err
	}
	u.restart()
	return nil
}

// Impact is bound: what restarting would interrupt.
func (u *Updates) Impact() RestartImpact {
	out := RestartImpact{
		Conversations: len(u.chat.held()),
		Busy:          len(u.chat.runningTurns()),
		Servers:       u.servers(),
		Lost:          []UnsavedFile{},
	}
	for _, f := range u.drafts.unsaved() {
		out.Unsaved++
		if !f.Kept {
			out.Lost = append(out.Lost, f)
		}
	}
	u.terminals.mu.Lock()
	for id := range u.terminals.open {
		if _, _, remote := splitID(id); !remote {
			out.Terminals++
		}
	}
	u.terminals.mu.Unlock()
	for _, s := range u.shares.List() {
		if s.State == ShareStarting || s.State == ShareLive {
			out.Links++
		}
	}
	return out
}

// servers counts the remembered server tabs by server: what the app knows of
// live sessions, from memory, with no request.
func (u *Updates) servers() []ServerImpact {
	count := map[string]int{}
	for _, tab := range u.projects.remoteTabs() {
		count[tab.Server]++
	}
	names := map[string]string{}
	for _, s := range u.projects.savedServers() {
		names[s.ID] = s.Name
		if s.Name == "" {
			names[s.ID] = s.Target
		}
	}
	out := []ServerImpact{}
	for id, n := range count {
		out = append(out, ServerImpact{Name: names[id], Sessions: n})
	}
	slices.SortFunc(out, func(a, b ServerImpact) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// atQuit is what the quit question says about the update: nil when quitting
// installs none. It runs on the main thread and only reads memory.
func (u *Updates) atQuit() *QuitUpdate {
	version, ok := u.manager.AtQuit()
	if !ok {
		return nil
	}
	return &QuitUpdate{Version: version, Servers: u.servers()}
}

// shutdown is the app ending: the download stops, and with a ready update the
// helper is started, unless the computer's session is ending too.
func (u *Updates) shutdown(sessionEnding bool) {
	u.manager.Shutdown(updateStopLimit)
	u.manager.Quit(sessionEnding)
}

// run takes up what an earlier run left, then asks for releases until ctx ends.
func (u *Updates) run(ctx context.Context, first, tick <-chan time.Time) {
	u.manager.Start(ctx)
	u.checker.run(ctx, first, tick, u.current, func() bool { return u.projects.Prefs().UpdateCheckOff })
}
