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
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// portfolioRow is the part of /api/portfolio's project row the app reads.
type portfolioRow struct {
	ID         string `json:"project_id"`
	Name       string `json:"project_name"`
	InProgress int    `json:"in_progress"`
	Blocked    int    `json:"blocked"`
	Done       int    `json:"done"`

	// ServerID and Server say which server's portfolio the row came from
	// (its id and display name); both are empty for this machine's. Rows
	// are keyed by server, so one project id on two servers is two rows.
	ServerID string `json:"-"`
	Server   string `json:"-"`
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

// Notice is one thing worth a system notification.
type Notice struct{ Title, Body string }

// changes compares two readings: a project with more blocked tasks than
// before needs a person; one whose tasks all finished is news. The first
// reading (prev nil) only sets the baseline.
func changes(prev, cur []portfolioRow) []Notice {
	if prev == nil {
		return nil
	}
	key := func(r portfolioRow) string { return r.ServerID + "\x00" + r.ID }
	before := map[string]portfolioRow{}
	for _, r := range prev {
		before[key(r)] = r
	}
	var out []Notice
	for _, r := range cur {
		b, seen := before[key(r)]
		if !seen {
			continue
		}
		name := r.Name
		if name == "" {
			name = r.ID
		}
		on := ""
		if r.Server != "" {
			on = " (on " + r.Server + ")"
		}
		if r.Blocked > b.Blocked {
			out = append(out, Notice{Title: name + " needs you", Body: fmt.Sprintf("%d blocked task(s)", r.Blocked) + on})
		}
		if b.InProgress > 0 && r.InProgress == 0 && r.Done > b.Done {
			out = append(out, Notice{Title: name, Body: fmt.Sprintf("Run finished: %d task(s) done", r.Done) + on})
		}
	}
	return out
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

// watchInterval is how often watch reads the portfolios.
const watchInterval = 15 * time.Second

// watcher reads this machine's portfolio and each connected server's
// (/r/<sid>/api/portfolio through the bridge, a 304 when nothing changed)
// and feeds the same changes and trayLabel. A server that is not connected
// raises nothing and keeps its last reading, so what changed meanwhile is
// raised when it is back.
type watcher struct {
	local   http.Handler
	bridge  http.Handler
	servers func() []ServerInfo
	notice  func(Notice)
	label   func(string)
	// findings, when set, gets each tick's readings: the agents' queued
	// reports about orch are read from them (findings.go).
	findings func([]findingSource)
	// last is the previous reading of each source: "" for this machine,
	// else a server id.
	last map[string][]portfolioRow
}

// poll takes one reading of every source.
func (w *watcher) poll() {
	if w.last == nil {
		w.last = map[string][]portfolioRow{}
	}
	var all []portfolioRow
	var sources []findingSource
	got := false
	read := func(src string, rows []portfolioRow, err error) {
		if err != nil {
			return // no projects yet, one being reopened, or offline
		}
		got = true
		all = append(all, rows...)
		for _, n := range changes(w.last[src], rows) {
			w.notice(n)
		}
		w.last[src] = rows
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
	if w.findings != nil {
		w.findings(sources)
	}
}

// watch reads the portfolios on every tick (watchInterval in production),
// for the tray label, the notifications and the agents' reports about orch
// (findings, when not nil).
func watch(local, bridge http.Handler, servers func() []ServerInfo, tick <-chan time.Time, notifier *notifications.NotificationService, setLabel func(string), quiet func() bool, findings func([]findingSource)) {
	asked := false
	seq := 0
	w := &watcher{local: local, bridge: bridge, servers: servers, label: setLabel, findings: findings}
	w.notice = func(n Notice) {
		if quiet() {
			return // turned off on the Settings page
		}
		if !asked {
			asked = true
			_, _ = notifier.RequestNotificationAuthorization()
		}
		seq++
		_ = notifier.SendNotification(notifications.NotificationOptions{
			ID: fmt.Sprintf("orch-%d", seq), Title: n.Title, Body: n.Body,
		})
	}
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
