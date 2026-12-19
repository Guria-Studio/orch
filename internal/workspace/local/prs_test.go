package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
)

// fakeClock is a Clock the test moves by hand.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{t: time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	c.t = c.t.Add(d)
	c.mu.Unlock()
}

// countingList is a ListPRsFunc that counts its calls and records the
// config it was given; result answers each call.
type countingList struct {
	calls  atomic.Int32
	mu     sync.Mutex
	cfgs   []vcs.Config
	result func(n int32) (vcs.PRList, error)
}

func (c *countingList) list(_ context.Context, _ string, cfg vcs.Config, _ []string) (vcs.PRList, error) {
	n := c.calls.Add(1)
	c.mu.Lock()
	c.cfgs = append(c.cfgs, cfg)
	c.mu.Unlock()
	if c.result == nil {
		return vcs.PRList{}, nil
	}
	return c.result(n)
}

func (c *countingList) lastCfg() vcs.Config {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cfgs) == 0 {
		return vcs.Config{}
	}
	return c.cfgs[len(c.cfgs)-1]
}

var twoPRs = vcs.PRList{PRs: []vcs.OpenPR{
	{Number: 7, URL: "https://x/7", Title: "seven", Branch: "orch/T7"},
	{Number: 8, URL: "https://x/8", Title: "eight", Branch: "main"},
}, Truncated: true}

func newTestLister(clock *fakeClock, fake *countingList) *PRLister {
	return NewPRLister(PRListerOptions{List: fake.list, Clock: clock.now})
}

// orchDir is an orch project folder (no git needed) whose config.yaml says yaml.
func orchDir(t *testing.T, yaml string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".orchestrator", "config.yaml"), []byte(yaml), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPRListerPendingThenOK(t *testing.T) {
	clock := newFakeClock()
	fake := &countingList{result: func(int32) (vcs.PRList, error) { return twoPRs, nil }}
	l := newTestLister(clock, fake)
	root := orchDir(t, "vcs:\n  provider: github\n")

	first := l.Summary(root, true)
	if first.State != "pending" || first.Open == nil || len(first.Open) != 0 {
		t.Fatalf("first = %+v; want pending with Open []", first)
	}
	l.wait()
	got := l.Summary(root, true)
	if got.State != "ok" || got.Provider != "github" || len(got.Open) != 2 || got.Open[0].Number != 7 ||
		got.Open[0].Branch != "orch/T7" || !got.Truncated {
		t.Fatalf("second = %+v; want ok with the fake's two PRs", got)
	}
	if want := clock.now().UTC().Format(time.RFC3339); got.ReadAt != want {
		t.Errorf("ReadAt = %q; want %q", got.ReadAt, want)
	}
	l.wait()
	if n := fake.calls.Load(); n != 1 {
		t.Errorf("List called %d times; want 1", n)
	}
}

func TestPRListerOneListingPerInterval(t *testing.T) {
	clock := newFakeClock()
	fake := &countingList{}
	l := newTestLister(clock, fake)
	root := orchDir(t, "")

	for i := 0; i < 60; i++ {
		l.Summary(root, true)
		l.wait()
		clock.advance(time.Second)
	}
	if n := fake.calls.Load(); n != 1 {
		t.Fatalf("60 calls over 59 s listed %d times; want 1", n)
	}
	// The clock now reads 60 s after the first listing began.
	l.Summary(root, true)
	l.wait()
	if n := fake.calls.Load(); n != 2 {
		t.Errorf("the call at 60 s listed %d times in all; want 2", n)
	}
}

func TestPRListerSingleFlight(t *testing.T) {
	clock := newFakeClock()
	release := make(chan struct{})
	started := make(chan struct{}, 1)
	fake := &countingList{result: func(int32) (vcs.PRList, error) {
		started <- struct{}{}
		<-release
		return twoPRs, nil
	}}
	l := newTestLister(clock, fake)
	root := orchDir(t, "")

	l.Summary(root, true)
	<-started
	clock.advance(2 * PRMinInterval)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if s := l.Summary(root, true); s.State != "pending" {
				t.Errorf("summary while in flight = %+v; want pending", s)
			}
		}()
	}
	wg.Wait()
	close(release)
	l.wait()
	if n := fake.calls.Load(); n != 1 {
		t.Errorf("List called %d times with one in flight; want 1", n)
	}
}

// Close ends the listing in flight and returns only once its refresh has:
// the real one runs gh, which writes under the host's HOME, so a refresh
// that outlived its daemon wrote into a folder being removed ("directory not
// empty" in t.TempDir's cleanup). After Close no refresh starts.
func TestPRListerCloseCancelsAndWaits(t *testing.T) {
	clock := newFakeClock()
	started := make(chan struct{}, 1)
	var ended atomic.Bool
	fake := &countingList{}
	l := NewPRLister(PRListerOptions{Clock: clock.now, List: func(ctx context.Context, dir string, cfg vcs.Config, env []string) (vcs.PRList, error) {
		_, _ = fake.list(ctx, dir, cfg, env)
		started <- struct{}{}
		<-ctx.Done() // a listing Close does not cancel holds the test until its timeout
		ended.Store(true)
		return vcs.PRList{}, ctx.Err()
	}})
	root := orchDir(t, "")

	l.Summary(root, true)
	<-started
	l.Close()
	if !ended.Load() {
		t.Fatal("Close returned with a refresh still in flight")
	}
	clock.advance(2 * PRMinInterval)
	if s := l.Summary(orchDir(t, ""), true); s.State != "pending" {
		t.Errorf("summary after Close = %+v; want pending, from the cache", s)
	}
	l.Summary(root, true)
	l.wait()
	if n := fake.calls.Load(); n != 1 {
		t.Errorf("List called %d times; want 1, none after Close", n)
	}
	l.Close() // a second Close does nothing
}

func TestPRListerFailureKeepsLastOK(t *testing.T) {
	clock := newFakeClock()
	long := strings.Repeat("x", 300)
	fake := &countingList{result: func(n int32) (vcs.PRList, error) {
		if n == 1 {
			return twoPRs, nil
		}
		return vcs.PRList{}, errors.New("gh: something\nHTTP 502: " + long)
	}}
	l := newTestLister(clock, fake)
	root := orchDir(t, "")

	l.Summary(root, true)
	l.wait()
	ok := l.Summary(root, true)
	clock.advance(PRMinInterval)
	l.Summary(root, true)
	l.wait()
	got := l.Summary(root, true)
	if got.State != "error" || !strings.HasPrefix(got.Detail, "HTTP 502: x") || len([]rune(got.Detail)) != maxPRDetail {
		t.Fatalf("after a failure = %+v; want error with the last line, %d characters", got, maxPRDetail)
	}
	if got.ReadAt != ok.ReadAt || got.Provider != ok.Provider || len(got.Open) != 2 || got.Open[1].Number != 8 {
		t.Errorf("after a failure = %+v; want the last ok listing %+v kept", got, ok)
	}
}

func TestPRListerCLIErrors(t *testing.T) {
	for _, c := range []struct {
		reason, state string
		detail        bool
	}{
		{"not found in PATH", "no_cli", false},
		{"not authenticated", "no_auth", true},
	} {
		t.Run(c.state, func(t *testing.T) {
			clock := newFakeClock()
			fake := &countingList{result: func(int32) (vcs.PRList, error) {
				return vcs.PRList{}, &vcs.CLIError{Binary: "gh", Reason: c.reason, Err: errors.New("run gh auth login")}
			}}
			l := newTestLister(clock, fake)
			root := orchDir(t, "")
			l.Summary(root, true)
			l.wait()
			got := l.Summary(root, true)
			if got.State != c.state || (got.Detail != "") != c.detail || got.Open == nil {
				t.Errorf("summary = %+v; want %s (detail %v)", got, c.state, c.detail)
			}
			if c.detail && !strings.Contains(got.Detail, "run gh auth login") {
				t.Errorf("detail = %q; want the CLI's message", got.Detail)
			}
		})
	}
}

func TestPRListerOrchProvider(t *testing.T) {
	for _, c := range []struct {
		yaml  string
		state string
		cfg   vcs.Config
	}{
		{"vcs:\n  provider: local\n", "off", vcs.Config{}},
		{"vcs:\n  provider: gitlab\n  host: git.corp.example\n", "ok", vcs.Config{Provider: "gitlab", Host: "git.corp.example"}},
		{"", "ok", vcs.Config{Provider: "github"}},
	} {
		clock := newFakeClock()
		fake := &countingList{}
		l := newTestLister(clock, fake)
		root := orchDir(t, c.yaml)
		l.Summary(root, true)
		l.wait()
		got := l.Summary(root, true)
		if got.State != c.state || got.Open == nil {
			t.Errorf("%q: summary = %+v; want %s", c.yaml, got, c.state)
		}
		n := fake.calls.Load()
		switch {
		case c.state == "off" && n != 0:
			t.Errorf("%q: List called %d times; want never", c.yaml, n)
		case c.state == "ok" && (n != 1 || fake.lastCfg() != c.cfg):
			t.Errorf("%q: List called %d times with %+v; want once with %+v", c.yaml, n, fake.lastCfg(), c.cfg)
		}
	}
}

func TestPRListerPlainFolderOrigin(t *testing.T) {
	isolateGit(t)
	for _, c := range []struct {
		origin string
		state  string
		cfg    vcs.Config
	}{
		{"git@github.com:o/r.git", "ok", vcs.Config{Provider: "github"}},
		{"https://gitlab.example.com/o/r.git", "ok", vcs.Config{Provider: "gitlab", Host: "gitlab.example.com"}},
		{"git@bitbucket.org:o/r.git", "unsupported", vcs.Config{}},
		{"", "off", vcs.Config{}},
	} {
		dir := filepath.Join(t.TempDir(), "plain")
		newRepo(t, dir)
		if c.origin != "" {
			gitIn(t, dir, "remote", "add", "origin", c.origin)
		}
		clock := newFakeClock()
		fake := &countingList{}
		l := newTestLister(clock, fake)
		l.Summary(dir, false)
		l.wait()
		got := l.Summary(dir, false)
		if got.State != c.state || got.Open == nil {
			t.Errorf("origin %q: summary = %+v; want %s", c.origin, got, c.state)
		}
		if c.state == "ok" && got.Provider != c.cfg.Provider {
			t.Errorf("origin %q: provider %q; want %q", c.origin, got.Provider, c.cfg.Provider)
		}
		n := fake.calls.Load()
		switch {
		case c.state != "ok" && n != 0:
			t.Errorf("origin %q: List called %d times; want never", c.origin, n)
		case c.state == "ok" && (n != 1 || fake.lastCfg() != c.cfg):
			t.Errorf("origin %q: List called %d times with %+v; want once with %+v", c.origin, n, fake.lastCfg(), c.cfg)
		}
	}
}
