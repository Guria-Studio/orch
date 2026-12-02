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
	// UsageOff are the ids of the CLIs whose usage ring is switched off; a
	// CLI not named (and every old file) has it on.
	UsageOff []string `json:"usageOff,omitempty"`
	// ClaudeLiveUsage lets the usage panel read Claude's 5-hour and weekly
	// numbers from Anthropic with the login Claude Code keeps (usage_claude.go).
	// Off unless the person turns it on; a file without the key has it off.
	ClaudeLiveUsage bool `json:"claudeLiveUsage,omitempty"`
	// BrowserRecent and BrowserHidden are the browser tab's start page: the
	// http(s) addresses visited (newest first) and the local servers the
	// person hid. The Browser service owns them; SetPrefs keeps what is saved.
	BrowserRecent []string `json:"browserRecent,omitempty"`
	BrowserHidden []string `json:"browserHidden,omitempty"`
	// VaultURL is the base address of the NSD vault (vault.go); the token is
	// never here. The Vault service owns it; SetPrefs keeps what is saved.
	VaultURL string `json:"vaultURL,omitempty"`
	// SpendBudgets are the weekly spend budgets of the pay-per-token CLIs, by
	// CLI id (usage_spend.go); a CLI not named has none. SetSpendBudget owns
	// them; SetPrefs keeps what is saved.
	SpendBudgets map[string]SpendBudget `json:"spendBudgets,omitempty"`
	// Language is the window's language: "en", "es" or "pt"; "" (and every
	// old file) follows the system's. Prefs reads it as "system" then.
	// SetLanguage owns it; SetPrefs keeps what is saved.
	Language string `json:"language,omitempty"`
}

// languages are the values SetLanguage takes; "system" is saved as "".
var languages = map[string]bool{"system": true, "en": true, "es": true, "pt": true}

// Prefs is bound: the preferences as saved, with Language read as "system"
// when it is unset or a value the window does not speak.
func (p *Projects) Prefs() Prefs {
	p.mu.RLock()
	defer p.mu.RUnlock()
	pr := p.settings.Prefs
	if pr.Language == "" || !languages[pr.Language] {
		pr.Language = "system"
	}
	return pr
}

// SetLanguage is bound: saves the window's language, one of system, en, es
// or pt; anything else is refused and changes nothing.
func (p *Projects) SetLanguage(lang string) error {
	if !languages[lang] {
		return fmt.Errorf("language %q: give system, en, es or pt", lang)
	}
	if lang == "system" {
		lang = ""
	}
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	p.settings.Prefs.Language = lang
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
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
	off, err := cleanUsageOff(pr.UsageOff)
	if err != nil {
		return err
	}
	pr.UsageOff = off
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	pr.BrowserRecent, pr.BrowserHidden = p.settings.Prefs.BrowserRecent, p.settings.Prefs.BrowserHidden
	pr.VaultURL = p.settings.Prefs.VaultURL
	pr.SpendBudgets = p.settings.Prefs.SpendBudgets
	pr.Language = p.settings.Prefs.Language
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
