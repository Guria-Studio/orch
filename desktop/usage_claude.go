package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Claude's live 5-hour and weekly windows, the numbers its own /usage shows.
//
// This is an OPT-IN (Prefs.ClaudeLiveUsage, off by default) because there is
// no local file that carries them: Claude Code does not log its rate limits,
// the ACP usage_update carries only context size and cost, and the status
// line's `rate_limits` goes to a script the person configured in their own
// settings, which orch does not touch. The one source left is the endpoint
// Claude Code's /usage calls (undocumented, community-documented):
//
//	GET https://api.anthropic.com/api/oauth/usage
//	Authorization: Bearer <the login's access token>
//	anthropic-beta: oauth-2025-04-20
//	-> {"five_hour":{"utilization":34.0,"resets_at":"<RFC 3339>"},"seven_day":{...},...}
//
// utilization is a percentage (0-100); a window can be null.
//
// The access token is read from the login Claude Code keeps (the macOS
// Keychain item "Claude Code-credentials", then ~/.claude/.credentials.json or
// $CLAUDE_CONFIG_DIR/.credentials.json), for each request, and it lives in
// one local variable: never cached, logged, written, or returned. Only the
// numeric percentages and reset times leave this file. An expired token is not
// refreshed (orch writes no credentials): the card says unavailable until
// Claude Code next renews it.

const (
	liveOK          = "ok"
	liveUnavailable = "unavailable"

	liveURL      = "https://api.anthropic.com/api/oauth/usage"
	liveBeta     = "oauth-2025-04-20"
	liveEvery    = time.Minute
	liveTimeout  = 5 * time.Second
	liveKeychain = 3 * time.Second
	liveMaxBody  = 64 << 10
)

type secRunner func(ctx context.Context, name string, args ...string) ([]byte, error)

// claudeLive is the one reader shared by every poll: it makes at most one
// request a minute and answers the polls in between from what it last saw.
type claudeLive struct {
	url    string
	client *http.Client
	run    secRunner
	now    func() time.Time
	goos   string

	mu      sync.Mutex
	lastTry time.Time
	ws      []UsageWindow // last good
	asOf    string
	status  string
}

func newClaudeLive() *claudeLive {
	return &claudeLive{
		url:    liveURL,
		client: &http.Client{Timeout: liveTimeout},
		run:    runArgv,
		now:    time.Now,
		goos:   runtime.GOOS,
	}
}

// claudeLiveShared is what the bound CLIUsage uses, so the minute is shared.
var claudeLiveShared = newClaudeLive()

// runArgv runs a program with an argument vector, never a shell.
func runArgv(ctx context.Context, name string, args ...string) ([]byte, error) {
	return exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- fixed program and arguments
}

// read returns the windows, when they were read, and "ok" or "unavailable".
// After a failure it keeps the last good windows with their own age.
func (l *claudeLive) read(home string, getenv func(string) string) ([]UsageWindow, string, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if !l.lastTry.IsZero() && now.Sub(l.lastTry) < liveEvery {
		return l.ws, l.asOf, l.status
	}
	l.lastTry = now
	ws, err := l.fetch(home, getenv, now)
	if err != nil {
		l.status = liveUnavailable
	} else {
		l.ws, l.asOf, l.status = ws, now.UTC().Format(time.RFC3339), liveOK
	}
	return l.ws, l.asOf, l.status
}

var errLive = errors.New("claude live usage unavailable") // no detail on purpose

func (l *claudeLive) fetch(home string, getenv func(string) string, now time.Time) ([]UsageWindow, error) {
	if !strings.HasPrefix(l.url, "https://") {
		return nil, errLive
	}
	token, err := l.token(home, getenv, now)
	if err != nil {
		return nil, errLive
	}
	ctx, cancel := context.WithTimeout(context.Background(), liveTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, l.url, nil)
	if err != nil {
		return nil, errLive
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("anthropic-beta", liveBeta)
	req.Header.Set("Accept", "application/json")
	c := *l.client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse } // the token goes nowhere else
	resp, err := c.Do(req)
	if err != nil {
		return nil, errLive
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, errLive
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, liveMaxBody+1))
	if err != nil || len(b) > liveMaxBody {
		return nil, errLive
	}
	return parseLiveUsage(b)
}

type liveWindow struct {
	Utilization *float64 `json:"utilization"`
	ResetsAt    *string  `json:"resets_at"`
}

// parseLiveUsage keeps only the named windows' percentage and reset time.
func parseLiveUsage(b []byte) ([]UsageWindow, error) {
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil, errLive
	}
	var out []UsageWindow
	for _, name := range []string{"five_hour", "seven_day", "seven_day_opus", "seven_day_sonnet"} {
		var w liveWindow
		if json.Unmarshal(raw[name], &w) != nil || w.Utilization == nil {
			continue // absent, null, or not a window
		}
		u := *w.Utilization / 100
		if u < 0 {
			u = 0
		} else if u > 1 {
			u = 1
		}
		var at int64
		if w.ResetsAt != nil {
			if t, err := time.Parse(time.RFC3339Nano, *w.ResetsAt); err == nil {
				at = t.Unix()
			}
		}
		out = append(out, UsageWindow{Window: name, Utilization: u, ResetsAt: at})
	}
	if len(out) == 0 {
		return nil, errLive
	}
	return out, nil
}

// token reads the access token, freshly. The keychain first on a Mac, then the
// credentials file; an expired one is refused.
func (l *claudeLive) token(home string, getenv func(string) string, now time.Time) (string, error) {
	var blobs [][]byte
	if l.goos == "darwin" {
		ctx, cancel := context.WithTimeout(context.Background(), liveKeychain)
		out, err := l.run(ctx, "security", "find-generic-password", "-s", "Claude Code-credentials", "-w")
		cancel()
		if err == nil {
			blobs = append(blobs, out)
		}
	}
	dir := getenv("CLAUDE_CONFIG_DIR")
	if dir == "" {
		dir = filepath.Join(home, ".claude")
	}
	if b, err := os.ReadFile(filepath.Join(dir, ".credentials.json")); err == nil { // #nosec G304 -- Claude Code's own credentials file
		blobs = append(blobs, b)
	}
	for _, b := range blobs {
		var c struct {
			Oauth struct {
				AccessToken string `json:"accessToken"`
				ExpiresAt   int64  `json:"expiresAt"` // ms
			} `json:"claudeAiOauth"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(string(b))), &c) != nil || c.Oauth.AccessToken == "" {
			continue
		}
		if c.Oauth.ExpiresAt != 0 && c.Oauth.ExpiresAt <= now.UnixMilli() {
			continue
		}
		return c.Oauth.AccessToken, nil
	}
	return "", errLive
}
