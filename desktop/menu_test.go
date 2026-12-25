package main

import (
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// planRoles is every role of a plan, whole menus and entries alike.
func planRoles(plan []menuGroup) []application.Role {
	var roles []application.Role
	for _, g := range plan {
		if g.label == "" {
			roles = append(roles, g.role)
		}
		roles = append(roles, g.items...)
	}
	return roles
}

func TestMenuPlan(t *testing.T) {
	names := map[application.Role]string{
		application.AppMenu: "AppMenu", application.FileMenu: "FileMenu", application.EditMenu: "EditMenu",
		application.WindowMenu: "WindowMenu", application.ViewMenu: "ViewMenu", application.HelpMenu: "HelpMenu",
		application.ToggleFullscreen: "ToggleFullscreen", application.Reload: "Reload",
		application.ForceReload: "ForceReload", application.OpenDevTools: "OpenDevTools",
	}
	always := []application.Role{application.AppMenu, application.FileMenu, application.EditMenu,
		application.WindowMenu, application.ToggleFullscreen}
	// Wails' whole View menu brings Reload along, in every build.
	never := []application.Role{application.HelpMenu, application.ViewMenu}
	reloads := []application.Role{application.Reload, application.ForceReload, application.OpenDevTools}

	for _, tt := range []struct {
		name      string
		dev       bool
		has, lack []application.Role
	}{
		{"release", false, always, append(slices.Clone(never), reloads...)},
		{"development", true, append(slices.Clone(always), reloads...), never},
	} {
		t.Run(tt.name, func(t *testing.T) {
			roles := planRoles(menuPlan(tt.dev))
			for _, r := range tt.has {
				if !slices.Contains(roles, r) {
					t.Errorf("the menu has no %s", names[r])
				}
			}
			for _, r := range tt.lack {
				if slices.Contains(roles, r) {
					t.Errorf("the menu has %s", names[r])
				}
			}
		})
	}
}

// The menus from left to right, and what is in View.
func TestMenuPlanLayout(t *testing.T) {
	view := []application.Role{application.ResetZoom, application.ZoomIn, application.ZoomOut,
		application.NoRole, application.ToggleFullscreen}
	devView := append([]application.Role{application.Reload, application.ForceReload, application.OpenDevTools,
		application.NoRole}, view...)
	for _, dev := range []bool{false, true} {
		want := view
		if dev {
			want = devView
		}
		plan := menuPlan(dev)
		if len(plan) != 5 {
			t.Fatalf("dev %v: %d menus, want 5", dev, len(plan))
		}
		for i, role := range []application.Role{application.AppMenu, application.FileMenu, application.EditMenu,
			application.NoRole, application.WindowMenu} {
			if plan[i].role != role {
				t.Errorf("dev %v: menu %d has role %d, want %d", dev, i, plan[i].role, role)
			}
		}
		if plan[3].label != "View" || !slices.Equal(plan[3].items, want) {
			t.Errorf("dev %v: menu 3 is %q with %v, want View with %v", dev, plan[3].label, plan[3].items, want)
		}
	}
}
