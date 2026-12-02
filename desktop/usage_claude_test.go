package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// fakeToken is not a credential: it is a marker the tests look for in places
// a real token must never reach.
const fakeToken = "FAKE-TOKEN-MARKER-NOT-A-CREDENTIAL"

func credsJSON(expires time.Time) string {
	return `{"claudeAiOauth":{"accessToken":"` + fakeToken + `","refreshToken":"FAKE-REFRESH","expiresAt":` + itoa(expires.UnixMilli()) + `}}`
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

const usageBody = `{"five_hour":{"utilization":34.0,"resets_at":"2026-12-01T15:00:00.000000+00:00"},"seven_day":{"utilization":61.5,"resets_at":"2026-12-05T00:00:00Z"},"seven_day_opus":null,"extra_usage":{"is_enabled":false}}`

type fakeKeychain struct {
	out   string
	err   error
	calls [][]string
}

func (k *fakeKeychain) run(_ context.Context, name string, args ...string) ([]byte, error) {
	k.calls = append(k.calls, append([]string{name}, args...))
	return []byte(k.out), k.err
}

type liveRig struct {
	live  *claudeLive
	kc    *fakeKeychain
	hits  *int32
	now   *time.Time
	saw   *http.Header
	srv   *httptest.Server
	home  string
	reply *func(w http.ResponseWriter)
}

func newRig(t *testing.T, status int, body string) *liveRig {
	t.Helper()
	var hits int32
	var saw http.Header
	reply := func(w http.ResponseWriter) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		saw = r.Header.Clone()
		reply(w)
	}))
	t.Cleanup(srv.Close)
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	kc := &fakeKeychain{out: credsJSON(now.Add(time.Hour))}
	l := newClaudeLive()
	l.url, l.client, l.run, l.now, l.goos = srv.URL, srv.Client(), kc.run, func() time.Time { return now }, "darwin"
	return &liveRig{live: l, kc: kc, hits: &hits, now: &now, saw: &saw, srv: srv, home: t.TempDir(), reply: &reply}
}

func noEnv(string) string { return "" }

// The numbers come back as fractions with a Unix reset; the token goes out in
// the header and in no other place.
func TestClaudeLiveReadsWindows(t *testing.T) {
	r := newRig(t, 200, usageBody)
	ws, asOf, status := r.live.read(r.home, noEnv)
	if status != liveOK || len(ws) != 2 {
		t.Fatalf("read = %+v %q %q", ws, asOf, status)
	}
	if ws[0].Window != "five_hour" || ws[0].Utilization != 0.34 || ws[0].ResetsAt != time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC).Unix() {
		t.Errorf("five_hour = %+v", ws[0])
	}
	if ws[1].Window != "seven_day" || ws[1].Utilization != 0.615 {
		t.Errorf("seven_day = %+v", ws[1])
	}
	if asOf != r.now.UTC().Format(time.RFC3339) {
		t.Errorf("asOf = %q", asOf)
	}
	if got := r.saw.Get("Authorization"); got != "Bearer "+fakeToken {
		t.Errorf("Authorization header not sent as a bearer token")
	}
	if r.saw.Get("anthropic-beta") != "oauth-2025-04-20" {
		t.Errorf("anthropic-beta = %q", r.saw.Get("anthropic-beta"))
	}
	if len(r.kc.calls) != 1 || strings.Join(r.kc.calls[0], " ") != "security find-generic-password -s Claude Code-credentials -w" {
		t.Errorf("keychain argv = %q", r.kc.calls)
	}
	out, _ := json.Marshal(struct {
		W []UsageWindow
		A string
		S string
	}{ws, asOf, status})
	if strings.Contains(string(out), fakeToken) {
		t.Error("the token leaked into what is returned")
	}
}

// At most one call a minute, shared across polls; failures count too.
func TestClaudeLiveIsRateLimited(t *testing.T) {
	r := newRig(t, 200, usageBody)
	r.live.read(r.home, noEnv)
	*r.now = r.now.Add(59 * time.Second)
	ws, _, status := r.live.read(r.home, noEnv)
	if atomic.LoadInt32(r.hits) != 1 || status != liveOK || len(ws) != 2 {
		t.Fatalf("hits = %d status %q: a second poll inside a minute must reuse the first", *r.hits, status)
	}
	*r.now = r.now.Add(2 * time.Second)
	r.live.read(r.home, noEnv)
	if atomic.LoadInt32(r.hits) != 2 {
		t.Errorf("hits = %d after a minute, want 2", *r.hits)
	}
}

// A refusal or a dead network is "unavailable": no windows, no error text, no
// token; the last good numbers stay with their own age.
func TestClaudeLiveFailsQuietly(t *testing.T) {
	r := newRig(t, 401, `{"error":{"message":"`+fakeToken+` invalid"}}`)
	ws, asOf, status := r.live.read(r.home, noEnv)
	if status != liveUnavailable || len(ws) != 0 || asOf != "" {
		t.Errorf("401 = %+v %q %q", ws, asOf, status)
	}

	r = newRig(t, 200, usageBody)
	r.live.read(r.home, noEnv)
	first := r.now.UTC().Format(time.RFC3339)
	*r.now = r.now.Add(2 * time.Minute)
	*r.reply = func(w http.ResponseWriter) { w.WriteHeader(500) }
	ws, asOf, status = r.live.read(r.home, noEnv)
	if status != liveUnavailable || len(ws) != 2 || asOf != first {
		t.Errorf("after a failure: %+v %q %q, want the old windows aged %s", ws, asOf, status, first)
	}
}

// An expired login is not refreshed (orch never writes credentials) and no
// request is made with it.
func TestClaudeLiveExpiredTokenMakesNoRequest(t *testing.T) {
	r := newRig(t, 200, usageBody)
	r.kc.out = credsJSON(r.now.Add(-time.Minute))
	if _, _, status := r.live.read(r.home, noEnv); status != liveUnavailable || atomic.LoadInt32(r.hits) != 0 {
		t.Errorf("status %q hits %d", status, *r.hits)
	}
}

// With no keychain entry the credentials file under ~/.claude (or
// CLAUDE_CONFIG_DIR) is read; a non-mac host never runs `security`.
func TestClaudeLiveFileFallback(t *testing.T) {
	r := newRig(t, 200, usageBody)
	r.kc.err = errors.New("exit 44")
	touch(t, filepath.Join(r.home, ".claude", ".credentials.json"), credsJSON(r.now.Add(time.Hour)))
	if _, _, status := r.live.read(r.home, noEnv); status != liveOK {
		t.Fatalf("file fallback: status %q", status)
	}

	r = newRig(t, 200, usageBody)
	r.live.goos = "linux"
	cfg := t.TempDir()
	touch(t, filepath.Join(cfg, ".credentials.json"), credsJSON(r.now.Add(time.Hour)))
	env := func(k string) string {
		if k == "CLAUDE_CONFIG_DIR" {
			return cfg
		}
		return ""
	}
	if _, _, status := r.live.read(r.home, env); status != liveOK || len(r.kc.calls) != 0 {
		t.Errorf("linux: status %q, security calls %d", status, len(r.kc.calls))
	}

	r = newRig(t, 200, usageBody)
	r.kc.err = errors.New("exit 44")
	if _, _, status := r.live.read(r.home, noEnv); status != liveUnavailable || atomic.LoadInt32(r.hits) != 0 {
		t.Errorf("no credentials anywhere: status %q hits %d", status, *r.hits)
	}
}

// The token goes to the one https host only: a plain-http target or a
// redirect is never followed with it.
func TestClaudeLiveRefusesPlainHTTPAndRedirects(t *testing.T) {
	r := newRig(t, 200, usageBody)
	r.live.url = strings.Replace(r.srv.URL, "https://", "http://", 1)
	if _, _, status := r.live.read(r.home, noEnv); status != liveUnavailable || atomic.LoadInt32(r.hits) != 0 {
		t.Errorf("http target: status %q hits %d", status, *r.hits)
	}

	var elsewhere int32
	other := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { atomic.AddInt32(&elsewhere, 1) }))
	defer other.Close()
	r = newRig(t, 200, usageBody)
	*r.reply = func(w http.ResponseWriter) { w.Header().Set("Location", other.URL); w.WriteHeader(302) }
	if _, _, status := r.live.read(r.home, noEnv); status != liveUnavailable || atomic.LoadInt32(&elsewhere) != 0 {
		t.Errorf("redirect followed: status %q, hits elsewhere %d", status, elsewhere)
	}
}

// A body larger than the cap is not parsed.
func TestClaudeLiveCapsTheBody(t *testing.T) {
	r := newRig(t, 200, `{"five_hour":{"utilization":10,"resets_at":null},"pad":"`+strings.Repeat("x", liveMaxBody)+`"}`)
	if ws, _, status := r.live.read(r.home, noEnv); status != liveUnavailable || len(ws) != 0 {
		t.Errorf("oversized: %+v %q", ws, status)
	}
}

// The card: off by default (no network, no keychain), on when the switch is.
func TestCLIUsageClaudeLiveSwitch(t *testing.T) {
	home := t.TempDir()
	touch(t, filepath.Join(home, ".claude", "x"), "")
	r := newRig(t, 200, usageBody)

	got := cliUsageWith(home, noEnv, nil, nil)
	if u, _ := byID(got, "claude"); u.Live != "off" || len(u.Windows) != 0 {
		t.Errorf("switch off: %+v", u)
	}
	if atomic.LoadInt32(r.hits) != 0 || len(r.kc.calls) != 0 {
		t.Error("the switch is off yet something was read")
	}

	got = cliUsageWith(home, noEnv, nil, r.live)
	u, _ := byID(got, "claude")
	if u.Live != liveOK || len(u.Windows) != 2 || u.Source != "Claude usage (live)" || u.Note != "" || u.AsOf == "" {
		t.Errorf("switch on: %+v", u)
	}
	if o, _ := byID(cliUsageWith(home, noEnv, map[string]bool{"claude": true}, r.live), "claude"); o.Live != "" || len(o.Windows) != 0 {
		t.Errorf("ring switched off still reads live: %+v", o)
	}
}

func TestPrefsClaudeLiveDefaultsOff(t *testing.T) {
	var p Prefs
	if err := json.Unmarshal([]byte(`{"defaultAgent":"x"}`), &p); err != nil || p.ClaudeLiveUsage {
		t.Errorf("an old file must load with the switch off: %+v %v", p, err)
	}
}
