package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"time"

	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// portfolioRow is the part of /api/portfolio's project row the app reads.
type portfolioRow struct {
	ID         string `json:"project_id"`
	Name       string `json:"project_name"`
	Root       string `json:"root"` // remote://<server id><path> on a server
	InProgress int    `json:"in_progress"`
	Blocked    int    `json:"blocked"`
	Done       int    `json:"done"`
	// Reason is why the server could not read the project, "" when it could.
	Reason string `json:"reason"`
	// Both are nil from a server older than them, and when a read failed on
	// the server. Run is nil too for a project that never ran.
	NeedsAttention *project.NeedsAttention `json:"needs_attention"`
	Run            *portfolioRun           `json:"run"`

	// ServerID and Server say which server's portfolio the row came from
	// (its id and display name); both are empty for this machine's. Rows
	// are keyed by server, so one project id on two servers is two rows.
	ServerID string `json:"-"`
	Server   string `json:"-"`
	// overRun is the last run known to be over (remember, notices.go).
	overRun string
}

// portfolioRun is a project's latest run. Status is live or ended.
type portfolioRun struct {
	ID        string `json:"run_id"`
	Status    string `json:"status"`
	EndReason string `json:"end_reason"`
}

// readPortfolio asks the in-process portfolio for its rows.
func readPortfolio(h http.Handler) ([]portfolioRow, error) {
	return readPortfolioAt(h, "/api/portfolio")
}

// readPortfolioAt reads the portfolio at path of h: "/api/portfolio" of the
// in-process one, "/r/<sid>/api/portfolio" of a server's through the bridge.
// An answer the bridge served from what it keeps while the server is not
// connected (X-Orch-Offline) is not a reading.
func readPortfolioAt(h http.Handler, path string) ([]portfolioRow, error) {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return nil, fmt.Errorf("%s: %d", path, rec.Code)
	}
	if since := rec.Header().Get(offlineHeader); since != "" {
		return nil, fmt.Errorf("%s: offline since %s", path, since)
	}
	var body struct {
		Projects []portfolioRow `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		return nil, err
	}
	return body.Projects, nil
}

// trayLabel is the number of tasks running across projects, or nothing.
func trayLabel(rows []portfolioRow) string {
	n := 0
	for _, r := range rows {
		n += r.InProgress
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d", n)
}

// watchInterval is how often the watcher reads the portfolios.
const watchInterval = 15 * time.Second

// inFolders is the rows of server's portfolio that are in folders. The
// portfolio has the folders of every Mac that uses the server, and the window
// shows only this Mac's (forFolders, frontend/src/api.ts).
func inFolders(rows []portfolioRow, server string, folders []string) []portfolioRow {
	var out []portfolioRow
	for _, r := range rows {
		if slices.ContainsFunc(folders, func(path string) bool { return workspace.QualifyRoot(server, path) == r.Root }) {
			out = append(out, r)
		}
	}
	return out
}

// watcher reads this machine's portfolio and each connected server's
// (/r/<sid>/api/portfolio through the bridge, a 304 when nothing changed)
// and feeds the same changes and trayLabel. A server that is not connected
// raises nothing and keeps its last reading, so what changed meanwhile is
// raised when it is back.
type watcher struct {
	local   http.Handler
	bridge  http.Handler
	servers func() []ServerInfo
	// folders is the paths of the folders this Mac added on a server.
	folders func(server string) []string
	notice  func(Notice)
	// ask is called at each reading that has a project to follow: it is then
	// worth asking for the system's permission.
	ask   func()
	lang  func() string // the notices' language
	label func(string)
	// findings, when set, gets each tick's readings: the agents' queued
	// reports about orch are read from them (findings.go).
	findings func([]findingSource)
	// share, when set, is called at each reading: the choice about error
	// reports may have changed in a terminal (Servers.shareChoice).
	share func()
	// last is what the next reading of each source is compared with
	// (remember, notices.go): "" for this machine, else a server id.
	last map[string][]portfolioRow
}

// poll takes one reading of every source.
func (w *watcher) poll() {
	if w.share != nil {
		w.share()
	}
	if w.last == nil {
		w.last = map[string][]portfolioRow{}
	}
	var all []portfolioRow
	var sources []findingSource
	got, followed := false, 0
	read := func(src string, rows []portfolioRow, err error) {
		if err != nil {
			return // no projects yet, one being reopened, or offline
		}
		got = true
		all = append(all, rows...)
		followed += len(rows)
		for _, n := range changes(w.last[src], rows, w.lang()) {
			w.notice(n)
		}
		w.last[src] = remember(w.last[src], rows)
	}
	rows, err := readPortfolio(w.local)
	read("", rows, err)
	if err == nil {
		sources = append(sources, findingSource{rows: rows})
	}
	if w.bridge != nil && w.servers != nil {
		for _, srv := range w.servers() {
			if srv.State != remote.StateConnected {
				continue
			}
			rows, err := readPortfolioAt(w.bridge, "/r/"+srv.ID+"/api/portfolio")
			// Another Mac's rows go no further: every use below is of this Mac's.
			rows = inFolders(rows, srv.ID, w.folders(srv.ID))
			name := srv.Name
			if name == "" {
				name = srv.Target
			}
			for i := range rows {
				rows[i].ServerID, rows[i].Server = srv.ID, name
			}
			read(srv.ID, rows, err)
			if err == nil {
				sources = append(sources, findingSource{serverID: srv.ID, server: name, rows: rows})
			}
		}
	}
	if got {
		w.label(trayLabel(all))
	}
	if followed > 0 {
		w.ask()
	}
	if w.findings != nil {
		w.findings(sources)
	}
}

// run reads the portfolios on every tick (watchInterval in production).
func (w *watcher) run(tick <-chan time.Time) {
	for range tick {
		w.poll()
	}
}

// trayIcon is a template icon (macOS tints it): a ring.
func trayIcon() ([]byte, error) {
	const size = 36
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	c := float64(size-1) / 2
	for y := range size {
		for x := range size {
			dx, dy := float64(x)-c, float64(y)-c
			if d := dx*dx + dy*dy; d <= 13*13 && d >= 7*7 {
				img.Set(x, y, color.NRGBA{A: 255})
			}
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, fmt.Errorf("drawing the tray icon: %w", err)
	}
	return buf.Bytes(), nil
}

// useLoginShellPath gives the app the PATH a terminal has. An app opened
// from the Finder gets launchd's bare PATH, where npx, uvx and the agents'
// CLIs are not; a conversation would fail to find them.
func useLoginShellPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}
	if p := loginShellPath(shell); p != "" {
		_ = os.Setenv("PATH", mergePath(p, os.Getenv("PATH")))
	}
}

// The probe itself lives in internal/workspace/local, where the server's
// daemon uses it too (F5.4.T3); these keep the desktop's names.
const pathMarker = local.PathMarker

func loginShellPath(shell string) string { return local.LoginShellPath(shell, local.ProbeTimeout) }

func parseShellPath(out string) string { return local.ParseShellPath(out) }

func mergePath(first, second string) string { return local.MergePath(first, second) }
