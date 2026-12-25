package main

import "github.com/wailsapp/wails/v3/pkg/application"

// The app's own menu. Without one Wails sets its default, whose Reload (⌘R)
// drops what is being written in the page and whose Help menu replaces the
// page with wails.io.

// menuGroup is one menu of the bar: a whole standard one (role), or one of
// our own (label) with its items, where application.NoRole is a separator.
type menuGroup struct {
	role  application.Role
	label string
	items []application.Role
}

// menuPlan is the menu bar from left to right. Only a development build can
// reload the page and open the developer tools. Wails' labels are kept.
func menuPlan(dev bool) []menuGroup {
	view := []application.Role{
		application.ResetZoom, application.ZoomIn, application.ZoomOut,
		application.NoRole,
		application.ToggleFullscreen,
	}
	if dev {
		view = append([]application.Role{
			application.Reload, application.ForceReload, application.OpenDevTools,
			application.NoRole,
		}, view...)
	}
	return []menuGroup{
		{role: application.AppMenu},
		{role: application.FileMenu}, // on macOS only Close, ⌘W: it hides the window (window.go)
		{role: application.EditMenu},
		{label: "View", items: view},
		{role: application.WindowMenu},
	}
}

// applicationMenu builds menuPlan. It needs the application: the standard
// menus take its name.
func applicationMenu(dev bool) *application.Menu {
	menu := application.NewMenu()
	for _, g := range menuPlan(dev) {
		if g.label == "" {
			menu.AddRole(g.role)
			continue
		}
		sub := menu.AddSubmenu(g.label)
		for _, role := range g.items {
			if role == application.NoRole {
				sub.AddSeparator()
				continue
			}
			sub.AddRole(role)
		}
	}
	return menu
}
