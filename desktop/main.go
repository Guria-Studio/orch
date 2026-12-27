// Command orch is orch's desktop app: conversations with ACP agents in each
// project, the projects' tasks beside them, a tray icon, and system
// notifications when a project needs a person.
//
// It is its own module so the CLI stays free of cgo and of Wails. It is a
// standard Wails v3 project: `wails3 dev` runs it with Vite's hot reload,
// `wails3 task package` builds bin/orch.app (see README.md).
package main

import (
	"context"
	"embed"
	"io/fs"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	wevents "github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"

	"github.com/Guria-Studio/orch/internal/telemetry/capture/appcapture"
)

// The window's page, built by Vite into frontend/dist/app (dist/README.md
// keeps the embed compiling before any build).
//
//go:embed all:frontend/dist
var dist embed.FS

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

// When the app looks at its queued error reports: a minute after it starts,
// then every quarter. It sends at most once an hour.
const (
	reportFirst = time.Minute
	reportWake  = 15 * time.Minute
)

// panicked reports a panic Wails recovered, logs it as Wails would and ends
// the app where Wails would have.
func panicked(d *application.PanicDetails) {
	fatal := appcapture.Recovered(d.Error, d.FullStackTrace)
	log.Printf("orch-desktop: panic: %v\n%s", d.Error, d.StackTrace)
	if fatal {
		os.Exit(1)
	}
}

func main() {
	// Asked by an installed older app whether this one loads: it says its
	// version and ends, before anything else (updateswap.go).
	if selfChecked() {
		return
	}
	// Run as the update helper, the app swaps itself and exits here: no
	// window, no service, no settings (updateswap.go).
	runUpdateHelperIfRequested()
	// Run by ssh as its askpass helper, the app answers the prompt and
	// exits here, before any window, tray or settings (askpass.go).
	runAskpassIfRequested()
	// A release app holds the running lock for its life; one replaced while
	// it was starting has opened the new one and ends.
	if holdUpdateLock(version) {
		return
	}
	// The app's own crashes, when a report could leave (appcapture).
	appcapture.Start(version)
	useLoginShellPath()

	settings, loadErr := loadSettings(settingsPath())
	if loadErr != nil {
		log.Printf("orch-desktop: %v; starting with no projects", loadErr)
		settings = Settings{} // nothing of a half-read file is used
	}
	projects := newProjects(settings)
	chat := newChatService()
	terminals := &Terminals{projects: projects, host: newLocalHost(projects)}
	browser := newBrowser(projects)
	shares := newTunnels(browser)
	notifier := notifications.New()
	// The system ssh and the server binaries next to the app (servers.go).
	servers := newServers(projects, nil, productionServers())
	bridge := newBridge(servers)
	tel := newTelemetry()
	tel.changed = servers.shareChoice
	terminals.servers = servers
	chat.projects, chat.servers = projects, servers
	// A remote root's files, git and search calls go to its server (router.go).
	rt := newRouter(terminals.host, servers)
	projects.router = rt
	files := &Files{projects: projects, router: rt}
	git := newGit(projects)
	git.router = rt
	search := newSearch(files, git)
	// The agents' reports about orch: asked about, or sent (findings.go).
	findings := newFindings(projects, projects, bridge)
	// The unsaved text of file tabs (drafts.go).
	drafts := newDrafts(draftsPath(devBuild), time.Now)
	// Quitting asks first when it would interrupt something (quit.go).
	quitting := newQuitter(drafts.unsaved, chat.runningTurns)
	// The in-app update: downloaded by itself, installed at quit
	// (updateservice.go).
	updates := newUpdates(desktopUpdates, version, projects, terminals, chat, shares, drafts)
	quitting.update = updates.atQuit
	quitting.skip = updates.manager.Skip
	quitting.sessionEnding = sessionEnding

	page, err := fs.Sub(dist, "frontend/dist/app")
	if err != nil {
		log.Fatal(err)
	}
	// What the window's errors are checked against.
	tel.window = &appcapture.Window{Assets: page, Now: time.Now}
	// Given to application.New, which comes before the window it shows.
	var reveal lateReveal
	app := application.New(application.Options{
		Name:        "orch",
		Description: "Run AI coding agents as a team",
		Services: []application.Service{
			application.NewService(chat),
			application.NewService(projects),
			application.NewService(files),
			application.NewService(newSidebar(projects, rt)),
			application.NewService(terminals),
			application.NewService(browser),
			application.NewService(shares),
			application.NewService(newSkills()),
			application.NewService(git),
			application.NewService(search),
			application.NewService(servers),
			application.NewService(findings),
			application.NewService(tel),
			application.NewService(drafts),
			application.NewService(&Quit{quitter: quitting}),
			application.NewService(updates),
			application.NewService(notifier),
			application.NewService(&Personal{projects: projects}),
			application.NewService(&Judge{projects: projects, servers: servers}),
		},
		// guard.go: only the window's own page reaches the bindings and the
		// API, and the page carries its Content-Security-Policy.
		Assets: appAssets(withLocalFiles(assets(application.AssetFileServerFS(page), projects, bridge), browser.fileHandler())),
		Mac: application.MacOptions{
			// Closing the window keeps orch in the tray: runs go on.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
		// A second launch ends here, after asking the first to show its window.
		SingleInstance: singleInstance(devBuild, reveal.call),
		ShouldQuit:     quitting.shouldQuit,
		PanicHandler:   panicked,
	})
	// After application.New (settingsfile.go says why).
	projects.asideSettings(loadErr, time.Now())
	chat.emit = func(name string, data any) { app.Event.Emit(name, data) }
	terminals.emit = chat.emit
	search.emit = chat.emit
	projects.emit = chat.emit
	servers.setEmit(chat.emit)
	files.emit = chat.emit
	browser.open = app.Browser.OpenURL
	shares.emit = chat.emit
	findings.emit = chat.emit
	quitting.emit = chat.emit
	quitting.quit = app.Quit
	updates.emit = chat.emit
	updates.restart = func() {
		quitting.approve()
		app.Quit()
	}
	// Every shared port's tunnel ends with the app (Quit, ⌘Q): none outlives it.
	app.OnShutdown(shares.shutdown)
	app.Menu.Set(applicationMenu(devBuild))

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "orch",
		Width:     1320,
		Height:    860,
		MinWidth:  900,
		MinHeight: 560,
		URL:       "/",
		// Files dragged from the Finder onto an element marked
		// data-file-drop-target (the file tree) arrive as one event.
		EnableFileDrop: true,
		// The page draws its own title bar: the traffic lights sit over the
		// sidebar, and the strip at the top drags the window. HiddenInset's
		// automatic toolbar style is AppKit's tall unified bar (buttons
		// centred at y 26, x 19-79 on macOS 26), off the page's strip; the
		// compact style puts them at y 13-27 (centre 20), x 12-72, so a 40 px
		// strip centres on them. index.css's --titlebar-h and
		// --traffic-lights-w hold the same numbers.
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 40, // the page's --titlebar-h
			TitleBar: application.MacTitleBar{
				AppearsTransparent:   true,
				HideTitle:            true,
				FullSizeContent:      true,
				UseToolbar:           true,
				HideToolbarSeparator: true,
				ToolbarStyle:         application.MacToolbarStyleUnifiedCompact,
			},
		},
		BackgroundColour: application.NewRGB(10, 10, 10), // the page's --color-bg
	})

	keeper := &windowKeeper{
		fullscreen:      window.IsFullscreen,
		leaveFullscreen: window.UnFullscreen,
		hide:            func() { window.Hide() },
		show:            func() { bringToFront(window) },
	}
	// A hook, not OnWindowEvent: Wails' own listener for this event destroys
	// the window, and only a hook runs before it and can cancel it. It cannot
	// hold a quit back: cleanup (Wails' application.go) drops every window from
	// the app's list before their closing events are handled, so on a quit
	// they find no window and this never runs.
	window.RegisterHook(wevents.Common.WindowClosing, func(e *application.WindowEvent) { keeper.closing(e.Cancel) })
	window.OnWindowEvent(wevents.Common.WindowFullscreen, func(*application.WindowEvent) { keeper.enteredFullscreen() })
	window.OnWindowEvent(wevents.Common.WindowUnFullscreen, func(*application.WindowEvent) { keeper.leftFullscreen() })
	// The Dock needs nothing: Wails shows the hidden window when its icon is
	// clicked and no window is visible.
	reveal.set(keeper.reveal)
	quitting.show = keeper.reveal
	notifier.OnNotificationResponse(noticeClicked(keeper.reveal, chat.emit))

	// Wails reports a drop with the paths and the drop target's attributes;
	// the page's file tree turns it into Files.Import.
	window.OnWindowEvent(wevents.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		app.Event.Emit("files-dropped", map[string]any{
			"files":   e.Context().DroppedFiles(),
			"details": e.Context().DropTargetDetails(),
		})
	})

	tray := app.SystemTray.New()
	if icon, err := trayIcon(); err == nil {
		tray.SetTemplateIcon(icon)
	} else {
		log.Printf("orch-desktop: %v; the tray shows the label only", err)
	}
	menu := app.NewMenu()
	menu.Add("Open orch").OnClick(func(*application.Context) { keeper.reveal() })
	menu.AddSeparator()
	menu.Add("Quit orch").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)

	ticker := time.NewTicker(watchInterval)
	defer ticker.Stop()
	notices := &noticeSender{
		quiet: projects.notificationsOff, authorize: notifier.RequestNotificationAuthorization, push: notifier.SendNotification,
		launched: time.Now(),
	}
	watching := &watcher{
		local: projects, bridge: bridge, servers: servers.List, folders: projects.remoteFolderPaths,
		notice: notices.send, ask: notices.ask, lang: projects.noticeLanguage,
		label: func(label string) { tray.SetLabel(label) }, findings: findings.check,
		share: servers.shareChoice,
	}
	go watching.run(ticker.C)
	// The daily look for a newer app (updates.go), until the app ends. Then a
	// download stops and a ready update is installed (updateservice.go).
	updatesCtx, stopUpdates := context.WithCancel(context.Background())
	app.OnShutdown(stopUpdates)
	// It waits for no send: nothing of the reports may hold a quit.
	app.OnShutdown(appcapture.Stop)
	app.OnShutdown(func() { updates.shutdown(quitting.sessionWasEnding()) })
	desktopUpdates.after = updates.manager.Checked
	projects.prefsSaved = func() { go updates.manager.Reconsider(updatesCtx) }
	updateTicker := time.NewTicker(updateWake)
	defer updateTicker.Stop()
	go updates.run(updatesCtx, time.After(updateFirstCheck), updateTicker.C)
	// Keep awake: a run started outside the app is held at the next tick.
	awakeTicker := time.NewTicker(watchInterval)
	defer awakeTicker.Stop()
	go func() {
		for range awakeTicker.C {
			projects.watchLocalRuns()
		}
	}()

	// Off the main thread, for as long as the app runs.
	reportTicker := time.NewTicker(reportWake)
	defer reportTicker.Stop()
	go appcapture.Run(updatesCtx, time.After(reportFirst), reportTicker.C)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// assets serves the projects' portfolio API (/api/…, and /p/<id>/… per
// project) from this process, and the window's page everywhere else; in
// `wails3 dev` that page is Vite's, through Wails' asset handler. There is no
// listener: nothing is reachable from outside the window. remote, when not
// nil, serves the servers' dashboards at /r/<sid>/… (the HTTP bridge,
// bridge.go), over each server's SSH connection: no port either.
func assets(page, projects, remote http.Handler) http.Handler {
	// Wails gives these requests RemoteAddr 192.0.2.1:1234; they come from
	// this process's own webview, so the dashboard's loopback-only writes
	// (notes, accept, stop, answer) must see them as local. Host localhost:0
	// as orch.http stamps it on a server (internal/workspace/local/orch.go):
	// no page has the origin http://localhost:0, so the dashboard's same-origin
	// check takes the window's own (wails://localhost) and no other, where a
	// bare localhost would match a page at http://localhost (port 80).
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "127.0.0.1:0"
		r.Host = "localhost:0"
		projects.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.Handle("/api/", local)
	mux.Handle("/p/", local)
	if remote != nil {
		mux.Handle("/r/", remote)
	}
	mux.Handle("/", page)
	return mux
}
