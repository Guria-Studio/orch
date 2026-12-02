// Command orch is orch's desktop app: conversations with ACP agents in each
// project, the projects' tasks beside them, a tray icon, and system
// notifications when a project needs a person.
//
// It is its own module so the CLI stays free of cgo and of Wails. It is a
// standard Wails v3 project: `wails3 dev` runs it with Vite's hot reload,
// `wails3 task package` builds bin/orch.app (see README.md).
package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// The window's page, built by Vite into frontend/dist/app (dist/README.md
// keeps the embed compiling before any build).
//
//go:embed all:frontend/dist
var dist embed.FS

// version is set at build time (-ldflags "-X main.version=…").
var version = "dev"

func main() {
	useLoginShellPath()

	settings, err := loadSettings(settingsPath())
	if err != nil {
		log.Printf("orch-desktop: %v; starting with no projects", err)
	}
	projects := newProjects(settings)
	chat := newChatService()
	terminals := &Terminals{projects: projects}
	notifier := notifications.New()

	page, err := fs.Sub(dist, "frontend/dist/app")
	if err != nil {
		log.Fatal(err)
	}
	app := application.New(application.Options{
		Name:        "orch",
		Description: "Run AI coding agents as a team",
		Services: []application.Service{
			application.NewService(chat),
			application.NewService(projects),
			application.NewService(&Files{projects: projects}),
			application.NewService(terminals),
			application.NewService(notifier),
		},
		Assets: application.AssetOptions{Handler: assets(application.AssetFileServerFS(page), projects)},
		Mac: application.MacOptions{
			// Closing the window keeps orch in the tray: runs go on.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	chat.emit = func(name string, data any) { app.Event.Emit(name, data) }
	terminals.emit = chat.emit

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "orch",
		Width:     1320,
		Height:    860,
		MinWidth:  900,
		MinHeight: 560,
		URL:       "/",
		// The page draws its own title bar: the traffic lights sit over the
		// sidebar, and the strip at the top drags the window.
		Mac: application.MacWindow{
			InvisibleTitleBarHeight: 38, // the page's --titlebar-h
			TitleBar:                application.MacTitleBarHiddenInset,
		},
		BackgroundColour: application.NewRGB(10, 10, 10), // the page's --color-bg
	})

	tray := app.SystemTray.New()
	if icon, err := trayIcon(); err == nil {
		tray.SetTemplateIcon(icon)
	} else {
		log.Printf("orch-desktop: %v; the tray shows the label only", err)
	}
	menu := app.NewMenu()
	menu.Add("Open orch").OnClick(func(*application.Context) {
		window.Show()
		window.Focus()
	})
	menu.AddSeparator()
	menu.Add("Quit orch").OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)

	go watch(projects, notifier, func(label string) { tray.SetLabel(label) }, projects.notificationsOff)

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// assets serves the projects' portfolio API (/api/…, and /p/<id>/… per
// project) from this process, and the window's page everywhere else; in
// `wails3 dev` that page is Vite's, through Wails' asset handler. There is no
// listener: nothing is reachable from outside the window.
func assets(page, projects http.Handler) http.Handler {
	// Wails gives these requests RemoteAddr 192.0.2.1:1234; they come from
	// this process's own webview, so the dashboard's loopback-only writes
	// (notes, accept, stop, answer) must see them as local.
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.RemoteAddr = "127.0.0.1:0"
		projects.ServeHTTP(w, r)
	})
	mux := http.NewServeMux()
	mux.Handle("/api/", local)
	mux.Handle("/p/", local)
	mux.Handle("/", page)
	return mux
}
