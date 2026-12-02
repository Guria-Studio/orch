package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Prefs are the window's own preferences, set on its Settings page and kept
// in desktop.json beside the folders.
type Prefs struct {
	// DefaultAgent is the agent[/model] a new conversation starts with.
	DefaultAgent string `json:"defaultAgent,omitempty"`
	// Shell is a terminal's shell, an absolute path; "" is $SHELL.
	Shell string `json:"shell,omitempty"`
	// FontSize is a terminal's font size in px, 8 to 32; 0 is the default.
	FontSize int `json:"fontSize,omitempty"`
	// NotificationsOff keeps the system notifications quiet.
	NotificationsOff bool `json:"notificationsOff,omitempty"`
}

// Prefs is bound: the preferences as saved.
func (p *Projects) Prefs() Prefs {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.settings.Prefs
}

// SetPrefs is bound: checks pr and saves it; a refused one changes nothing.
func (p *Projects) SetPrefs(pr Prefs) error {
	pr.DefaultAgent = strings.TrimSpace(pr.DefaultAgent)
	pr.Shell = strings.TrimSpace(pr.Shell)
	if pr.FontSize != 0 && (pr.FontSize < 8 || pr.FontSize > 32) {
		return fmt.Errorf("font size %d: give 8 to 32", pr.FontSize)
	}
	if pr.Shell != "" {
		if !filepath.IsAbs(pr.Shell) {
			return fmt.Errorf("shell %q: give its full path, e.g. /bin/zsh", pr.Shell)
		}
		info, err := os.Stat(pr.Shell)
		if err != nil {
			return fmt.Errorf("shell %s: %w", pr.Shell, err)
		}
		if info.IsDir() || info.Mode()&0o111 == 0 {
			return fmt.Errorf("shell %s is not an executable", pr.Shell)
		}
	}
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	p.settings.Prefs = pr
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// About is what the Settings page says about this copy of the app.
type About struct {
	Version string `json:"version"`
	// Orch is the orch on PATH that conversations get as their MCP server;
	// "" when there is none. OrchVersion is what it says it is.
	Orch        string `json:"orch"`
	OrchVersion string `json:"orchVersion"`
	Settings    string `json:"settings"` // the settings file
}

// About is bound.
func (p *Projects) About() About {
	a := About{Version: version, Settings: p.path}
	if orch, err := exec.LookPath("orch"); err == nil {
		a.Orch = orch
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, orch, "--version").Output(); err == nil { // #nosec G204 -- orch from PATH, no input
			a.OrchVersion = strings.TrimSpace(string(out))
		} else if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			a.OrchVersion = "unknown"
		}
	}
	return a
}

// notificationsOff reports whether the person turned the notifications off.
func (p *Projects) notificationsOff() bool { return p.Prefs().NotificationsOff }
