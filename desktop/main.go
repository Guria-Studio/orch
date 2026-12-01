// Command orch-desktop is orch's desktop app: the portfolio dashboard of
// every project, a tray icon, system notifications when a project needs a
// person, and conversations with ACP agents inside the window.
//
// It is its own module so the CLI stays free of cgo and of Wails; build it
// with `-tags purego` to need no C toolchain either (see README.md).
package main

import (
	"embed"
	"io/fs"
	"log"
	"net/http"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

//go:embed ui
var uiFiles embed.FS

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
	notifier := notifications.New()

	ui, err := fs.Sub(uiFiles, "ui")
	if err != nil {
		log.Fatal(err)
	}
	app := application.New(application.Options{
		Name:        "orch",
		Description: "Run AI coding agents as a team",
		Services: []application.Service{
			application.NewService(chat),
			application.NewService(projects),
			application.NewService(notifier),
		},
		Assets: application.AssetOptions{Handler: assets(ui, projects)},
		Mac: application.MacOptions{
			// Closing the window keeps orch in the tray: runs go on.
			ApplicationShouldTerminateAfterLastWindowClosed: false,
		},
	})
	chat.emit = func(name string, data any) { app.Event.Emit(name, data) }

	window := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:     "orch",
		Width:     1320,
		Height:    860,
		MinWidth:  900,
		MinHeight: 560,
		URL:       "/app/",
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

	go watch(projects, notifier, func(label string) { tray.SetLabel(label) })

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}

// assets serves the app's own page under /app/ and the projects' portfolio
// (dashboard routes and SPA) everywhere else, from this process: there is no
// listener, so nothing is reachable from outside the window.
func assets(ui fs.FS, projects http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/app/", http.StripPrefix("/app/", http.FileServerFS(ui)))
	mux.Handle("/", projects)
	return mux
}
