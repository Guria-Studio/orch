package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"time"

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

const pathMarker = "__ORCH_PATH__"

func loginShellPath(shell string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	// -i as well as -l: zsh reads .zshrc only when interactive, and that is
	// where nvm, pnpm or ~/.local/bin usually join PATH (editors ask the same
	// way). printenv prints the exported, colon-joined PATH, which fish's own
	// $PATH (a list) is not.
	out, err := exec.CommandContext(ctx, shell, "-i", "-l", "-c", "printf '"+pathMarker+"'; /usr/bin/printenv PATH").Output() // #nosec G204 G702 -- $SHELL, the user's own login shell, exec'd without another shell
	if err != nil {
		return ""
	}
	return parseShellPath(string(out))
}

// parseShellPath takes the PATH after the marker: a login shell's profile
// may print anything before it.
func parseShellPath(out string) string {
	i := strings.LastIndex(out, pathMarker)
	if i < 0 {
		return ""
	}
	return strings.TrimSpace(out[i+len(pathMarker):])
}

// mergePath is first's entries, then second's that first lacks.
func mergePath(first, second string) string {
	seen := map[string]bool{}
	var out []string
	for _, p := range append(strings.Split(first, ":"), strings.Split(second, ":")...) {
		if p != "" && !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return strings.Join(out, ":")
}
