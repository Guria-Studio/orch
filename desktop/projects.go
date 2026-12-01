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
	"strings"
	"sync"

	"github.com/Guria-Studio/orch/internal/cli"
)

// Settings is what the app keeps between launches.
type Settings struct {
	// Projects is a glob of project directories, as `orch dashboard
	// --portfolio` takes: ~/code/* serves every orch project under ~/code.
	Projects string `json:"projects"`
}

func settingsPath() string {
	dir, err := os.UserConfigDir()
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

func saveSettings(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o600)
}

// Projects serves the portfolio of the configured projects and lets the
// window change which ones (bound as a service).
type Projects struct {
	path string

	mu       sync.RWMutex
	settings Settings
	handler  http.Handler
	closeAll func()
	err      error
}

func newProjects(s Settings) *Projects {
	p := &Projects{path: settingsPath(), settings: s}
	if s.Projects != "" {
		p.err = p.open(s.Projects)
	}
	return p
}

// open serves the projects matching pattern, replacing what was served.
func (p *Projects) open(pattern string) error {
	h, closeAll, err := cli.PortfolioHandler(context.Background(), expandHome(pattern), nil)
	if err != nil {
		return err
	}
	p.mu.Lock()
	old := p.closeAll
	p.handler, p.closeAll, p.err = h, closeAll, nil
	p.mu.Unlock()
	if old != nil {
		old()
	}
	return nil
}

// ServeHTTP is the portfolio, or a pointer to the app's setup page while no
// projects are configured.
func (p *Projects) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	p.mu.RLock()
	h := p.handler
	p.mu.RUnlock()
	if h == nil {
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/app/#setup", http.StatusFound)
			return
		}
		http.Error(w, "no projects configured: choose them in orch's setup", http.StatusServiceUnavailable)
		return
	}
	h.ServeHTTP(w, r)
}

// Status is the projects setting and why it does not load, if it does not.
type Status struct {
	Pattern string `json:"pattern"`
	Error   string `json:"error,omitempty"`
}

// Status is bound: the setup page shows it.
func (p *Projects) Status() Status {
	p.mu.RLock()
	defer p.mu.RUnlock()
	st := Status{Pattern: p.settings.Projects}
	if p.err != nil {
		st.Error = p.err.Error()
	}
	return st
}

// SetPattern is bound: it serves the projects matching pattern and saves it.
// A pattern that opens nothing is refused and nothing changes.
func (p *Projects) SetPattern(pattern string) error {
	pattern = strings.TrimSpace(pattern)
	if pattern == "" {
		return errors.New("give a folder or a glob, e.g. ~/code/*")
	}
	if err := p.open(pattern); err != nil {
		return err
	}
	p.mu.Lock()
	p.settings.Projects = pattern
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// ServiceShutdown releases the projects' databases.
func (p *Projects) ServiceShutdown() error {
	p.mu.Lock()
	closeAll := p.closeAll
	p.closeAll = nil
	p.mu.Unlock()
	if closeAll != nil {
		closeAll()
	}
	return nil
}

func expandHome(path string) string {
	if path == "~" || strings.HasPrefix(path, "~/") {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, strings.TrimPrefix(path, "~"))
		}
	}
	return path
}
