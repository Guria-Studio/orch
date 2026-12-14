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
	"github.com/wailsapp/wails/v3/pkg/services/notifications"
)

// portfolioRow is the part of /api/portfolio's project row the app reads.
type portfolioRow struct {
	ID         string `json:"project_id"`
	Name       string `json:"project_name"`
	InProgress int    `json:"in_progress"`
	Blocked    int    `json:"blocked"`
	Done       int    `json:"done"`
}

// readPortfolio asks the in-process portfolio for its rows.
func readPortfolio(h http.Handler) ([]portfolioRow, error) {
	req := httptest.NewRequest(http.MethodGet, "/api/portfolio", nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		return nil, fmt.Errorf("/api/portfolio: %d", rec.Code)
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
	before := map[string]portfolioRow{}
	for _, r := range prev {
		before[r.ID] = r
	}
	var out []Notice
	for _, r := range cur {
		b, seen := before[r.ID]
		if !seen {
			continue
		}
		name := r.Name
		if name == "" {
			name = r.ID
		}
		if r.Blocked > b.Blocked {
			out = append(out, Notice{Title: name + " needs you", Body: fmt.Sprintf("%d blocked task(s)", r.Blocked)})
		}
		if b.InProgress > 0 && r.InProgress == 0 && r.Done > b.Done {
			out = append(out, Notice{Title: name, Body: fmt.Sprintf("Run finished: %d task(s) done", r.Done)})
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

// watch polls the portfolio every 15 s, for the tray label and the
// notifications.
func watch(h http.Handler, notifier *notifications.NotificationService, setLabel func(string), quiet func() bool) {
	asked := false
	var prev []portfolioRow
	for range time.Tick(15 * time.Second) {
		rows, err := readPortfolio(h)
		if err != nil {
			continue // no projects yet, or one being reopened
		}
		setLabel(trayLabel(rows))
		for _, n := range changes(prev, rows) {
			if quiet() {
				break // turned off on the Settings page
			}
			if !asked {
				asked = true
				_, _ = notifier.RequestNotificationAuthorization()
			}
			_ = notifier.SendNotification(notifications.NotificationOptions{
				ID: fmt.Sprintf("orch-%d", time.Now().UnixNano()), Title: n.Title, Body: n.Body,
			})
		}
		prev = rows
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
