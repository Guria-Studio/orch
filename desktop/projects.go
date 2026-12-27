package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Settings is what the app keeps between launches.
type Settings struct {
	// Projects are folders with orch projects, or globs of them as `orch
	// dashboard --portfolio` takes (~/code/* is every project under ~/code),
	// added one at a time and served together.
	Projects []string `json:"projects"`
	Prefs
	// Remote is this Mac's servers and what it opened on them (settings.go);
	// absent from an older file, which loads with it empty.
	Remote
	// Trust is the folders' own agent commands (agenttrust.go) and run
	// commands (runtrust.go) the person allowed; absent from an older file,
	// which trusts none.
	Trust
}

// UnmarshalJSON also reads phase 1's file, whose projects was one pattern.
func (s *Settings) UnmarshalJSON(b []byte) error {
	var raw struct {
		Projects json.RawMessage `json:"projects"`
		Prefs
		Remote
		Trust
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	s.Prefs = raw.Prefs
	s.Remote = raw.Remote
	s.Trust = raw.Trust
	var one string
	if json.Unmarshal(raw.Projects, &one) == nil {
		if one != "" {
			s.Projects = []string{one}
		}
		return nil
	}
	if len(raw.Projects) == 0 || string(raw.Projects) == "null" {
		return nil
	}
	return json.Unmarshal(raw.Projects, &s.Projects)
}

func settingsPath() string {
	dir, err := userConfigDir()
	if err != nil {
		dir = os.TempDir()
	}
	return filepath.Join(dir, "orch", "desktop.json")
}

// loadSettings reads path; a missing file is the first launch, not an error.
func loadSettings(path string) (Settings, error) {
	var s Settings
	b, err := os.ReadFile(path) // #nosec G304 -- the app's own settings file
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, fmt.Errorf("reading %s: %w", path, err)
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("reading %s: %w; fix or delete the file", path, err)
	}
	return s, nil
}

// saveSettings replaces the file at path with s (settingsfile.go). One that
// is there and does not load, or did not at startup and stayed there, is left
// alone: it holds what s does not.
func saveSettings(path string, s Settings) error {
	_, refused := refusedSettings.Load(path)
	if _, err := loadSettings(path); refused || err != nil {
		return codedErr("settings.unreadable", "orch could not read "+path+", so nothing is saved until you restart orch", "path", path)
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(b, '\n'))
}

// Projects serves the portfolio of the configured projects and lets the
// window add and remove them (bound as a service).
type Projects struct {
	path string

	change sync.Mutex // one Add or Remove at a time

	mu       sync.RWMutex
	settings Settings
	handler  http.Handler
	served   *servedRoots // handler's folders (files.go)
	closeAll func()
	err      error
	// notice is what SettingsNotice answers (settingsfile.go).
	notice SettingsNotice
	// noticeLang is the language the page shows, "" until it says it
	// (SetNoticeLanguage).
	noticeLang string

	// router sends the run methods of a root to its host and emit sends the
	// "run-output" events; main wires both after the services exist.
	router   *router
	emit     func(name string, data any)
	attaches runAttaches
	// askedRuns is, by root as the page names it, the hash of the commands
	// its last refused run was shown with (runtrust.go); guarded by mu.
	askedRuns map[string]string
	// repos is what Clone and CreateNew run on this Mac (newproject.go);
	// nil is defaultRepos. Tests swap it.
	repos workspace.Repos
	// awake keeps the Mac awake while a run goes (keepawake.go); nil holds
	// nothing.
	awake *keepAwake
	// prefsSaved runs after SetPrefs changes an update switch, when set
	// (main()).
	prefsSaved func()
}

func newProjects(s Settings) *Projects {
	p := &Projects{path: settingsPath(), settings: s, awake: newKeepAwake()}
	if len(s.Projects) > 0 {
		h, closeAll, err := open(s.Projects)
		p.install(h, closeAll, err)
	}
	return p
}

// open opens the projects of every path; none is no portfolio, not an error.
func open(paths []string) (http.Handler, func(), error) {
	if len(paths) == 0 {
		return nil, nil, nil
	}
	expanded := make([]string, len(paths))
	for i, path := range paths {
		expanded[i] = expandHome(path)
	}
	return cli.PortfolioHandler(context.Background(), expanded, nil)
}

// install serves h, releasing what was served before.
func (p *Projects) install(h http.Handler, closeAll func(), err error) {
	p.mu.Lock()
	old := p.closeAll
	p.handler, p.closeAll, p.err = h, closeAll, err
	p.served = &servedRoots{handler: h}
	p.mu.Unlock()
	if old != nil {
		old()
	}
}

// ServeHTTP is the portfolio's API, or 503 while no projects are configured
// (the window then shows its setup).
func (p *Projects) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.RLock()
	h := p.handler
	p.mu.RUnlock()
	if h == nil {
		http.Error(w, "no projects configured: choose them in orch's setup", http.StatusServiceUnavailable)
		return
	}
	h.ServeHTTP(w, r)
}

// Status is the configured folders and why they do not load, if they do not.
type Status struct {
	Paths []string `json:"paths"`
	Error string   `json:"error,omitempty"`
}

// Status is bound: the setup shows it.
func (p *Projects) Status() Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	st := Status{Paths: slices.Clone(p.settings.Projects)}
	if st.Paths == nil {
		st.Paths = []string{}
	}
	if p.err != nil {
		st.Error = p.err.Error()
	}
	return st
}

// Add is bound: it serves the projects in path (a folder, or a glob of
// folders) beside the others and saves the list. A path that matches no folder
// is refused (files.folder_not_found) and nothing changes. One already listed
// is kept once; when a folder of it is not served (its drive was not connected
// when the app started), the list is opened again.
func (p *Projects) Add(path string) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return errors.New("give a folder or a glob, e.g. ~/code/*")
	}
	p.change.Lock()
	defer p.change.Unlock()
	dirs := matchFolders(path)
	if len(dirs) == 0 {
		return codedErr("files.folder_not_found", "no folder matches "+path, "path", path)
	}
	p.mu.RLock()
	paths := slices.Clone(p.settings.Projects)
	p.mu.RUnlock()
	listed := slices.Contains(paths, path)
	if listed {
		served := p.folders()
		if !slices.ContainsFunc(dirs, func(dir string) bool { return !slices.Contains(served, dir) }) {
			return nil
		}
	} else {
		paths = append(paths, path)
	}
	h, closeAll, err := open(paths)
	if err != nil {
		return err
	}
	if listed {
		p.install(h, closeAll, nil)
		return nil
	}
	return p.save(paths, h, closeAll, nil)
}

// matchFolders is the folders path names, matched as the portfolio does
// (cli.PortfolioFolders), clean as its rows are.
func matchFolders(path string) []string {
	matches, _ := cli.PortfolioFolders(expandHome(path)) // a malformed pattern matches nothing
	var dirs []string
	for _, m := range matches {
		if fi, err := os.Stat(m); err == nil && fi.IsDir() {
			dirs = append(dirs, filepath.Clean(m))
		}
	}
	return dirs
}

// SavedEntry is bound: what of the saved list covers folder, itself or a glob
// that matches it, whether or not the folder is there; "" when nothing does.
// Add of that entry is how to try again a folder that was not found.
func (p *Projects) SavedEntry(folder string) string {
	if folder == "" {
		return ""
	}
	folder = filepath.Clean(folder)
	p.mu.RLock()
	defer p.mu.RUnlock()
	for _, entry := range p.settings.Projects {
		pattern := filepath.Clean(expandHome(entry))
		if ok, _ := filepath.Match(pattern, folder); ok || pattern == folder {
			return entry
		}
	}
	return ""
}

// Remove is bound: it stops serving path's projects and saves the list. The
// rest are served even if one of them no longer opens: its error shows in
// Status, and it can be removed in turn.
func (p *Projects) Remove(path string) error {
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.RLock()
	paths := slices.DeleteFunc(slices.Clone(p.settings.Projects), func(s string) bool { return s == path })
	p.mu.RUnlock()
	h, closeAll, err := open(paths)
	return p.save(paths, h, closeAll, err)
}

func (p *Projects) save(paths []string, h http.Handler, closeAll func(), err error) error {
	p.install(h, closeAll, err)
	p.mu.Lock()
	p.settings.Projects = paths
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// ChooseFolder is bound: the system's folder picker, for Add. An empty path
// is a cancel.
func (p *Projects) ChooseFolder() (string, error) {
	return application.Get().Dialog.OpenFile().
		SetTitle("Add orch projects").
		CanChooseDirectories(true).
		CanChooseFiles(false).
		CanCreateDirectories(false).
		PromptForSingleSelection()
}

// ServiceShutdown releases the projects' databases.
func (p *Projects) ServiceShutdown() error {
	p.mu.Lock()
	closeAll := p.closeAll
	p.closeAll = nil
	p.mu.Unlock()
	p.awake.release()
	if closeAll != nil {
		closeAll()
	}
	return nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := userHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}
