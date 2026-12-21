package main

import (
	"slices"
	"strings"
)

// statusBarSwitches are the footer items Settings › Status bar can switch off
// (the update notice has no switch). = StatusBarSwitch in src/statusBar.ts.
var statusBarSwitches = []string{"tasks", "quota", "agents", "spend", "server", "terminals", "branch", "ports", "projects", "refresh"}

// cleanStatusBarOff is the Settings page's list of switched-off items made
// safe to keep: trimmed, blanks and duplicates dropped, ids this build does
// not know dropped (a file from a later build may hold more), sorted. It is
// never an error; nothing to keep gives nil, like UsageOff.
func cleanStatusBarOff(ids []string) []string {
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || !slices.Contains(statusBarSwitches, id) || slices.Contains(out, id) {
			continue
		}
		out = append(out, id)
	}
	slices.Sort(out)
	return out
}
