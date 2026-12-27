package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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
	// StatusBarOff are the ids of the footer items switched off in Settings ›
	// Status bar (statusbar.go); an item not named (and every old file) shows.
	StatusBarOff []string `json:"statusBarOff,omitempty"`
	// ClaudeLiveUsage lets the usage panel read Claude's 5-hour and weekly
	// numbers from Anthropic with the login Claude Code keeps (usage_claude.go).
	// Off unless the person turns it on; a file without the key has it off.
	ClaudeLiveUsage bool `json:"claudeLiveUsage,omitempty"`
	// BrowserRecent and BrowserHidden are the browser tab's start page: the
	// http(s) addresses visited (newest first) and the local servers the
	// person hid. The Browser service owns them; SetPrefs keeps what is saved.
	BrowserRecent []string `json:"browserRecent,omitempty"`
	BrowserHidden []string `json:"browserHidden,omitempty"`
	// SpendBudgets are the weekly spend budgets of the pay-per-token CLIs, by
	// CLI id (usage_spend.go); a CLI not named has none. SetSpendBudget owns
	// them; SetPrefs keeps what is saved.
	SpendBudgets map[string]SpendBudget `json:"spendBudgets,omitempty"`
	// Language is the window's language: "en", "es" or "pt"; "" (and every
	// old file) follows the system's. Prefs reads it as "system" then.
	// SetLanguage owns it; SetPrefs keeps what is saved.
	Language string `json:"language,omitempty"`
	// UpdateCheckOff stops the daily look for a newer app (updates.go); a
	// file without the key checks.
	UpdateCheckOff bool `json:"updateCheckOff,omitempty"`
	// UpdateDownloadOff stops a newer app being downloaded by itself
	// (appupdate.Policy); a file without the key downloads.
	UpdateDownloadOff bool `json:"updateDownloadOff,omitempty"`
	// KeepAwake is "run" to keep the Mac from idle sleep while an `orch run`
	// goes (keepawake.go, macOS only); "" (and every old file) is Off.
	KeepAwake string `json:"keepAwake,omitempty"`
	// The confirmations the person turned off (Settings > Confirmations);
	// a file without the keys asks, as the app always did. Only the page
	// reads them: ConfirmCodeRunOff is a chat code block's Run of several
	// lines (a block with control characters still asks), and
	// ConfirmWorktreeWriteOff the first Source Control write in a task's
	// worktree.
	ConfirmCodeRunOff       bool `json:"confirmCodeRunOff,omitempty"`
	ConfirmWorktreeWriteOff bool `json:"confirmWorktreeWriteOff,omitempty"`
	// FindingsAutoSend has the app send the agents' new reports about orch
	// by itself, as public issues, instead of asking (findings.go); a file
	// without the key asks. Global, not per project. Findings.SetAutoSend
	// owns it; SetPrefs keeps what is saved.
	FindingsAutoSend bool `json:"findingsAutoSend,omitempty"`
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

// setFindingsAutoSend saves Prefs.FindingsAutoSend (Findings.SetAutoSend).
func (p *Projects) setFindingsAutoSend(on bool) error {
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	p.settings.Prefs.FindingsAutoSend = on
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
	if pr.KeepAwake != "" && pr.KeepAwake != keepAwakeRun {
		return fmt.Errorf("keep awake %q: give %q or nothing (off)", pr.KeepAwake, keepAwakeRun)
	}
	off, err := cleanUsageOff(pr.UsageOff)
	if err != nil {
		return err
	}
	pr.UsageOff = off
	pr.StatusBarOff = cleanStatusBarOff(pr.StatusBarOff)
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	pr.BrowserRecent, pr.BrowserHidden = p.settings.Prefs.BrowserRecent, p.settings.Prefs.BrowserHidden
	pr.SpendBudgets = p.settings.Prefs.SpendBudgets
	pr.Language = p.settings.Prefs.Language
	pr.FindingsAutoSend = p.settings.Prefs.FindingsAutoSend
	// The updates follow their switches (updateservice.go).
	was := p.settings.Prefs
	if p.prefsSaved != nil && (was.UpdateCheckOff != pr.UpdateCheckOff || was.UpdateDownloadOff != pr.UpdateDownloadOff) {
		defer p.prefsSaved()
	}
	p.settings.Prefs = pr
	s := p.settings
	p.mu.Unlock()
	if pr.KeepAwake != keepAwakeRun {
		p.awake.release()
	}
	return saveSettings(p.path, s)
}

// About is what the Settings page says about this copy of the app.
type About struct {
	Version string `json:"version"`
	// Orch is the orch the app runs (conversations' MCP server, `orch init`):
	// the build bundled with the app, else the one on PATH; "" when there is
	// none. OrchSource says which ("bundled" or "path"), OrchVersion is what
	// it says it is, and OrchMismatch is true when that is not the app's
	// version (a PATH orch of another release).
	Orch         string `json:"orch"`
	OrchSource   string `json:"orchSource"`
	OrchVersion  string `json:"orchVersion"`
	OrchMismatch bool   `json:"orchMismatch"`
	Settings     string `json:"settings"` // the settings file
	// OnPath is the orch a terminal finds on PATH (the login shell's, which
	// the app took at launch), whichever orch the app runs; "" when there is
	// none, so `orch` in a terminal says "command not found".
	OnPath string `json:"onPath"`
	// KeepAwake is whether this host can keep the computer awake during a
	// run (macOS: keepawake.go); the page hides the setting otherwise.
	KeepAwake bool `json:"keepAwake"`
}

// About is bound.
func (p *Projects) About() About {
	a := About{Version: version, Settings: p.path, KeepAwake: p.awake != nil && p.awake.goos == "darwin"}
	if r := appOrch(); r.lookPath != nil {
		if path, err := r.lookPath("orch"); err == nil {
			a.OnPath = path
		}
	}
	if o := appOrch().resolve(); o.Path != "" {
		a.Orch, a.OrchSource = o.Path, o.Source
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if out, err := exec.CommandContext(ctx, o.Path, "--version").Output(); err == nil { // #nosec G204 -- the app's own orch, no input
			a.OrchVersion = strings.TrimSpace(string(out))
		} else if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
			a.OrchVersion = "unknown"
		}
		a.OrchMismatch = orchVersionMismatch(version, a.OrchVersion)
	}
	return a
}

// notificationsOff reports whether the person turned the notifications off.
func (p *Projects) notificationsOff() bool { return p.Prefs().NotificationsOff }

// SetNoticeLanguage is bound: the page says which language it shows, and the
// notices use it (notices.go). It is not saved, and a value the notices do not
// speak changes nothing.
func (p *Projects) SetNoticeLanguage(lang string) {
	if _, ok := noticeTexts[lang]; !ok {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.noticeLang = lang
}

// noticeLanguage is the language of the notices. Until the page has said it,
// the saved one, and English when that is the system's, which only the page
// can resolve.
func (p *Projects) noticeLanguage() string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, lang := range []string{p.noticeLang, p.settings.Prefs.Language} {
		if _, ok := noticeTexts[lang]; ok {
			return lang
		}
	}
	return "en"
}

// Remote is what desktop.json keeps about servers (arch 002, *Data model*).
// Absent means empty, so an older file loads unchanged, and a file with
// none of it saves without these keys. Nothing secret is here: a target is
// what the person typed for ssh, which reads ~/.ssh itself.
type Remote struct {
	// ClientID names this Mac in a server's folder registry: 16 hex, made
	// the first time a connection needs it (clientID).
	ClientID string `json:"clientId,omitempty"`
	// Servers are the saved servers, in the order they were added.
	Servers []SavedServer `json:"servers,omitempty"`
	// RemoteFolders are the server folders this Mac added (F6.1.T5).
	RemoteFolders []RemoteFolder `json:"remoteFolders,omitempty"`
	// RemoteTabs are the remote terminals and chats to reopen on launch
	// (D21; F5.7.T4 keeps them).
	RemoteTabs []RemoteTab `json:"remoteTabs,omitempty"`
}

// SavedServer is one saved server: its 8-hex id, the ssh target as typed
// (devbox, me@100.64.0.7:2222) and its display name.
type SavedServer struct {
	ID     string `json:"id"`
	Target string `json:"target"`
	Name   string `json:"name"`
}

// RemoteFolder is a folder of a server that this Mac added.
type RemoteFolder struct {
	Server string `json:"server"`
	Path   string `json:"path"`
}

// randomHex is n random bytes as 2n lowercase hex digits.
func randomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random id: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// idTries bounds the draws of a server id that collides with a saved one
// (8 hex digits: a collision is already unlikely once).
const idTries = 16

// savedServers is a copy of the saved servers.
func (p *Projects) savedServers() []SavedServer {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return slices.Clone(p.settings.Servers)
}

// savedServer is the saved server id, if there is one.
func (p *Projects) savedServer(id string) (SavedServer, bool) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	i := slices.IndexFunc(p.settings.Servers, func(s SavedServer) bool { return s.ID == id })
	if i < 0 {
		return SavedServer{}, false
	}
	return p.settings.Servers[i], true
}

// remoteTabs is a copy of the saved remote tabs, never nil.
func (p *Projects) remoteTabs() []RemoteTab {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]RemoteTab{}, p.settings.RemoteTabs...)
}

// saveRemote writes desktop.json with r as its remote part and, once that
// is on disk, keeps r in memory too: a failed write changes nothing. The
// caller holds p.change, as every writer of the settings does, so nothing
// else changes them in between.
func (p *Projects) saveRemote(r Remote) error {
	p.mu.RLock()
	s := p.settings
	p.mu.RUnlock()
	s.Remote = r
	if err := saveSettings(p.path, s); err != nil {
		return err
	}
	p.mu.Lock()
	p.settings.Remote = r
	p.mu.Unlock()
	return nil
}

// remote is a copy of the remote part whose slices the caller may change.
func (p *Projects) remote() Remote {
	p.mu.RLock()
	defer p.mu.RUnlock()
	r := p.settings.Remote
	r.Servers = slices.Clone(r.Servers)
	r.RemoteFolders = slices.Clone(r.RemoteFolders)
	r.RemoteTabs = slices.Clone(r.RemoteTabs)
	return r
}

// addServer saves target (already checked) as a server named name, with a
// fresh id, and returns it; a target already saved is returned as it is,
// with existed set, and nothing is written.
func (p *Projects) addServer(target, name string) (srv SavedServer, existed bool, err error) {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	if i := slices.IndexFunc(r.Servers, func(s SavedServer) bool { return s.Target == target }); i >= 0 {
		return r.Servers[i], true, nil
	}
	for range idTries {
		id, err := randomHex(4)
		if err != nil {
			return SavedServer{}, false, err
		}
		if slices.ContainsFunc(r.Servers, func(s SavedServer) bool { return s.ID == id }) {
			continue
		}
		srv = SavedServer{ID: id, Target: target, Name: name}
		r.Servers = append(r.Servers, srv)
		if err := p.saveRemote(r); err != nil {
			return SavedServer{}, false, err
		}
		return srv, false, nil
	}
	return SavedServer{}, false, errors.New("no free server id after 16 tries")
}

// removeServer forgets server id with its folders and tabs, and reports
// whether it was saved; nothing on the server is touched (FR-2).
func (p *Projects) removeServer(id string) (bool, error) {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	n := len(r.Servers)
	r.Servers = slices.DeleteFunc(r.Servers, func(s SavedServer) bool { return s.ID == id })
	if len(r.Servers) == n {
		return false, nil
	}
	r.RemoteFolders = slices.DeleteFunc(r.RemoteFolders, func(f RemoteFolder) bool { return f.Server == id })
	r.RemoteTabs = slices.DeleteFunc(r.RemoteTabs, func(t RemoteTab) bool { return t.Server == id })
	return true, p.saveRemote(r)
}

// renameServer sets server id's display name (already cleaned) and reports
// whether it was saved; nothing is written when the name is the same.
func (p *Projects) renameServer(id, name string) (bool, error) {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	i := slices.IndexFunc(r.Servers, func(s SavedServer) bool { return s.ID == id })
	if i < 0 {
		return false, nil
	}
	if r.Servers[i].Name == name {
		return true, nil
	}
	r.Servers[i].Name = name
	return true, p.saveRemote(r)
}

// addRemoteTab records a remote terminal or chat to reopen on launch (D21).
// The tab of the same server and session is updated in place, and a tab with
// no title keeps the one it had; a server that is no longer saved records
// nothing, so a late attach cannot bring a removed server's tab back.
func (p *Projects) addRemoteTab(tab RemoteTab) error {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	if !slices.ContainsFunc(r.Servers, func(s SavedServer) bool { return s.ID == tab.Server }) {
		return nil
	}
	same := func(t RemoteTab) bool { return t.Server == tab.Server && t.Session == tab.Session }
	if i := slices.IndexFunc(r.RemoteTabs, same); i >= 0 {
		if tab.Title == "" {
			tab.Title = r.RemoteTabs[i].Title
		}
		if r.RemoteTabs[i] == tab {
			return nil
		}
		r.RemoteTabs[i] = tab
	} else {
		r.RemoteTabs = append(r.RemoteTabs, tab)
	}
	return p.saveRemote(r)
}

// removeRemoteTab forgets the remote tab of session on server; nothing is
// written when there is none.
func (p *Projects) removeRemoteTab(server, session string) error {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	n := len(r.RemoteTabs)
	r.RemoteTabs = slices.DeleteFunc(r.RemoteTabs, func(t RemoteTab) bool { return t.Server == server && t.Session == session })
	if len(r.RemoteTabs) == n {
		return nil
	}
	return p.saveRemote(r)
}

// remoteFolders is a copy of the server folders this Mac added, on every
// server, in the order they were added; never nil.
func (p *Projects) remoteFolders() []RemoteFolder {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return append([]RemoteFolder{}, p.settings.RemoteFolders...)
}

// remoteFolderPaths is the folders this Mac added on server, in the order
// they were added.
func (p *Projects) remoteFolderPaths(server string) []string {
	p.mu.RLock()
	defer p.mu.RUnlock()
	var out []string
	for _, f := range p.settings.RemoteFolders {
		if f.Server == server {
			out = append(out, f.Path)
		}
	}
	return out
}

// addRemoteFolder saves path (absolute and clean, already admitted by the
// server) as a folder of server; a server no longer saved or a folder saved
// already writes nothing.
func (p *Projects) addRemoteFolder(server, path string) error {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	f := RemoteFolder{Server: server, Path: path}
	if !slices.ContainsFunc(r.Servers, func(s SavedServer) bool { return s.ID == server }) || slices.Contains(r.RemoteFolders, f) {
		return nil
	}
	r.RemoteFolders = append(r.RemoteFolders, f)
	return p.saveRemote(r)
}

// removeRemoteFolder forgets path of server and reports whether it was saved.
func (p *Projects) removeRemoteFolder(server, path string) (bool, error) {
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	n := len(r.RemoteFolders)
	r.RemoteFolders = slices.DeleteFunc(r.RemoteFolders, func(f RemoteFolder) bool { return f.Server == server && f.Path == path })
	if len(r.RemoteFolders) == n {
		return false, nil
	}
	return true, p.saveRemote(r)
}

// clientID is this Mac's client id, made and saved the first time.
func (p *Projects) clientID() (string, error) {
	p.mu.RLock()
	id := p.settings.ClientID
	p.mu.RUnlock()
	if id != "" {
		return id, nil
	}
	p.change.Lock()
	defer p.change.Unlock()
	r := p.remote()
	if r.ClientID != "" { // made by a call that held p.change first
		return r.ClientID, nil
	}
	id, err := randomHex(8)
	if err != nil {
		return "", err
	}
	r.ClientID = id
	if err := p.saveRemote(r); err != nil {
		return "", err
	}
	return id, nil
}
