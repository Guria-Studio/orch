package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/budget"
)

// ---- The captured Python payloads ---------------------------------------

// capturedPOST is one request Python's Notifier really made, recorded by a
// local HTTP server. See testdata/README.md for how.
type capturedPOST struct {
	Path        string `json:"path"`
	ContentType string `json:"content_type"`
	Body        string `json:"body"`
}

func loadCaptured(t *testing.T) []capturedPOST {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "python-payloads.json")) // #nosec G304 -- a test-local literal
	if err != nil {
		t.Fatalf("reading the captured payloads: %v", err)
	}
	var out []capturedPOST
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatalf("decoding the captured payloads: %v", err)
	}
	if len(out) == 0 {
		t.Fatal("the capture is empty")
	}
	return out
}

// messageOf pulls the human-visible text out of a captured body, whichever
// field the channel uses.
func messageOf(t *testing.T, body string) string {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatalf("decoding %q: %v", body, err)
	}
	for _, field := range []string{"text", "content"} {
		if v, ok := m[field].(string); ok {
			return v
		}
	}
	t.Fatalf("no text/content field in %q", body)
	return ""
}

// recorder is a webhook that records what it was sent.
type recorder struct {
	mu     sync.Mutex
	bodies []string
	types  []string
	// status is what it answers; 0 means 200 for slack and 204 for discord.
	status int
	srv    *httptest.Server
}

func newRecorder(t *testing.T, status int) *recorder {
	t.Helper()
	r := &recorder{status: status}
	r.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		r.bodies = append(r.bodies, string(body))
		r.types = append(r.types, req.Header.Get("Content-Type"))
		r.mu.Unlock()

		code := r.status
		if code == 0 {
			// Mirror the real services: Slack 200, Discord 204.
			code = http.StatusOK
			if strings.Contains(req.URL.Path, "discord") {
				code = http.StatusNoContent
			}
		}
		w.WriteHeader(code)
	}))
	t.Cleanup(r.srv.Close)
	return r
}

func (r *recorder) slackURL() string   { return r.srv.URL + "/slack/hook" }
func (r *recorder) discordURL() string { return r.srv.URL + "/discord/hook" }

func (r *recorder) got() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.bodies...)
}

func (r *recorder) contentTypes() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.types...)
}

// ---- Messages match what Python sent ------------------------------------

// TestMessagesMatchPython is the point of the captured fixture: the text that
// lands in someone's channel is compared against the text Python really sent,
// for the same inputs.
//
// The comparison is on the decoded message rather than on the raw body, and
// that is deliberate. Python's json.dumps defaults put a space after the
// colon and escape non-ASCII (`—` for the em dash); Go's encoder does
// neither. Both are the same JSON to Slack and to Discord, and pinning the
// whitespace would be pinning json.dumps's defaults rather than anything a
// human sees. The message itself is the contract, and it is compared byte for
// byte.
func TestMessagesMatchPython(t *testing.T) {
	captured := loadCaptured(t)

	// The capture was produced by this sequence; see testdata/README.md.
	calls := []struct {
		name string
		run  func(n *Notifier)
	}{
		{
			name: "blocked, with a multi-line reason",
			run: func(n *Notifier) {
				n.Blocked(context.Background(), "F1.T3",
					"spec ambiguous: two readings of the acceptance criteria\nsecond line is dropped")
			},
		},
		{
			name: "ci blocked",
			run: func(n *Notifier) {
				n.CIBlocked(context.Background(), "F1.T3", "https://github.com/o/r/pull/42", 3)
			},
		},
		{name: "the default test message", run: func(n *Notifier) { n.Test(context.Background(), "") }},
		{name: "a custom test message", run: func(n *Notifier) { n.Test(context.Background(), "a custom message") }},
		{name: "blocked with no reason", run: func(n *Notifier) { n.Blocked(context.Background(), "F2.T1", "") }},
	}

	if len(captured) != len(calls)*2 {
		t.Fatalf("the capture has %d POSTs for %d calls across 2 channels; it is out of step with this test",
			len(captured), len(calls))
	}

	for i, c := range calls {
		t.Run(c.name, func(t *testing.T) {
			rec := newRecorder(t, 0)
			n := &Notifier{
				SlackWebhook:   rec.slackURL(),
				DiscordWebhook: rec.discordURL(),
				Timeout:        5 * time.Second,
			}
			c.run(n)

			sent := rec.got()
			if len(sent) != 2 {
				t.Fatalf("posted %d times, want one per channel", len(sent))
			}
			// Both channels carry the same text; only the field differs.
			wantSlack := messageOf(t, captured[i*2].Body)
			wantDiscord := messageOf(t, captured[i*2+1].Body)
			if wantSlack != wantDiscord {
				t.Fatalf("the capture disagrees between channels: %q vs %q", wantSlack, wantDiscord)
			}
			for j, body := range sent {
				if got := messageOf(t, body); got != wantSlack {
					t.Errorf("channel %d sent\n  %q\nPython sent\n  %q", j, got, wantSlack)
				}
			}
		})
	}
}

// TestFieldNamesMatchTheServices: Slack reads `text`, Discord reads
// `content`. Swapping them produces a 200 and an empty message, which is the
// kind of failure nobody notices.
func TestFieldNamesMatchTheServices(t *testing.T) {
	rec := newRecorder(t, 0)
	n := &Notifier{SlackWebhook: rec.slackURL(), DiscordWebhook: rec.discordURL()}
	n.Test(context.Background(), "hello")

	sent := rec.got()
	if len(sent) != 2 {
		t.Fatalf("posted %d times, want 2", len(sent))
	}
	var slack, discord map[string]any
	if err := json.Unmarshal([]byte(sent[0]), &slack); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(sent[1]), &discord); err != nil {
		t.Fatal(err)
	}
	if _, ok := slack["text"]; !ok {
		t.Errorf("the slack payload has no `text`: %v", slack)
	}
	if _, ok := discord["content"]; !ok {
		t.Errorf("the discord payload has no `content`: %v", discord)
	}

	for _, ct := range rec.contentTypes() {
		if ct != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", ct)
		}
	}
}

// TestStalledMessage: Go only (#255), so there is no Python capture to hold
// it to. What it waits on is cut like a block reason: a long list in a team
// channel is noise.
func TestStalledMessage(t *testing.T) {
	rec := newRecorder(t, 0)
	n := &Notifier{SlackWebhook: rec.slackURL()}
	n.Stalled(context.Background(), 30*time.Minute,
		"CI on F1.T3 (https://github.com/o/r/pull/42)\nsecond line is dropped")

	sent := rec.got()
	if len(sent) != 1 {
		t.Fatalf("posted %d times, want 1", len(sent))
	}
	want := ":hourglass: orch: no progress for 30m0s — waiting on CI on F1.T3 (https://github.com/o/r/pull/42)"
	if got := messageOf(t, sent[0]); got != want {
		t.Errorf("sent\n  %q\nwant\n  %q", got, want)
	}
}

// The agent watch's two messages (Go only). What the agent was doing is left
// out when it is not known, and cut like a block reason when it is long.
func TestAgentStuckMessage(t *testing.T) {
	const stop = " — stop it with `orch task stop --id F1.T3` (without `--hold` the task is dispatched again at once)"
	stall := AgentStuck{TaskID: "F1.T3", Model: "opus", For: 10 * time.Minute}
	loop := AgentStuck{TaskID: "F1.T3", Model: "opus", For: 25*time.Minute + 400*time.Millisecond, Looping: true}
	doing := func(a AgentStuck, what string) AgentStuck { a.Doing = what; return a }
	const stalled = ":hourglass: orch: task `F1.T3` (opus) looks stuck: silent for 10m0s"
	const looping = ":repeat: orch: task `F1.T3` (opus) looks stuck: repeating the same call for 25m0s"
	for _, tt := range []struct {
		name string
		a    AgentStuck
		want string
	}{
		{"stalled", doing(stall, "Bash make build"), stalled + ", last doing: Bash make build" + stop},
		{"stalled, doing unknown", stall, stalled + stop},
		{"looping", doing(loop, "Bash go test ./..."), looping + ": Bash go test ./..." + stop},
		{"looping, doing unknown", doing(loop, "  \n"), looping + stop},
		{"the first line only", doing(stall, "Bash cat <<EOF\nsecond"), stalled + ", last doing: Bash cat <<EOF" + stop},
		{"a long call is cut", doing(stall, strings.Repeat("x", 250)), stalled + ", last doing: " + strings.Repeat("x", 200) + stop},
		{"a known token withholds the call", doing(stall, "Bash push ghp_"+strings.Repeat("A1b2", 9)),
			stalled + ", last doing: withheld: it holds a GitHub token" + stop},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rec := newRecorder(t, 0)
			(&Notifier{DiscordWebhook: rec.discordURL()}).AgentStuck(context.Background(), tt.a)
			sent := rec.got()
			if len(sent) != 1 {
				t.Fatalf("posted %d times, want 1", len(sent))
			}
			if got := messageOf(t, sent[0]); got != tt.want {
				t.Errorf("sent\n  %q\nwant\n  %q", got, tt.want)
			}
		})
	}
}

// ---- The reason line -----------------------------------------------------

func TestFirstLine(t *testing.T) {
	tests := []struct {
		name   string
		reason string
		want   string
	}{
		{name: "empty becomes unknown", reason: "", want: "unknown"},
		{name: "whitespace only becomes unknown", reason: "  \n\t ", want: "unknown"},
		{name: "a one-line reason survives", reason: "spec ambiguous", want: "spec ambiguous"},
		{name: "surrounding whitespace is trimmed", reason: "  spec ambiguous  ", want: "spec ambiguous"},
		{name: "only the first line is sent", reason: "first\nsecond\nthird", want: "first"},
		{name: "a carriage return also ends the line", reason: "first\r\nsecond", want: "first"},
		{
			name:   "past 200 characters it is cut",
			reason: strings.Repeat("x", 250),
			want:   strings.Repeat("x", 200),
		},
		{
			// Python slices a str, so the limit counts characters. Cutting
			// bytes would both shorten the message and split a rune.
			name:   "the limit counts characters, not bytes",
			reason: strings.Repeat("é", 250),
			want:   strings.Repeat("é", 200),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := firstLine(tt.reason, reasonMaxChars); got != tt.want {
				t.Errorf("firstLine(%d chars) = %q (%d chars), want %d chars",
					len([]rune(tt.reason)), truncForMsg(got), len([]rune(got)), len([]rune(tt.want)))
			}
		})
	}
}

func truncForMsg(s string) string {
	r := []rune(s)
	if len(r) <= 40 {
		return s
	}
	return string(r[:40]) + "…"
}

// ---- Disabled is free ----------------------------------------------------

// TestDisabledNotifierDoesNothing. The engine builds one unconditionally and
// calls it on every block, so an unconfigured project must pay nothing and a
// nil one must not panic.
func TestDisabledNotifierDoesNothing(t *testing.T) {
	t.Run("the zero value", func(t *testing.T) {
		var n Notifier
		if n.Enabled() {
			t.Error("a notifier with no URLs is not enabled")
		}
		n.Blocked(context.Background(), "T-1", "boom")
		n.CIBlocked(context.Background(), "T-1", "", 1)
		n.Stalled(context.Background(), time.Minute, "CI")
		n.AgentStuck(context.Background(), AgentStuck{TaskID: "T-1"})
		n.ServerDown(context.Background(), "http://127.0.0.1:1", nil, "down")
		n.ServerBack(context.Background(), "http://127.0.0.1:1", time.Minute)
		n.HandedOver(context.Background(), "T-1", "a", "b", "ci", time.Minute)
		n.HandoverCapped(context.Background(), "T-1", 3, nil)
		if n.Test(context.Background(), "x") {
			t.Error("Test reported success with no channels")
		}
	})

	t.Run("a nil notifier", func(t *testing.T) {
		var n *Notifier
		if n.Enabled() {
			t.Error("nil is not enabled")
		}
		// Must not panic: the engine holds one of these whether or not the
		// project configured it.
		n.Blocked(context.Background(), "T-1", "boom")
		n.CIBlocked(context.Background(), "T-1", "", 1)
		n.Stalled(context.Background(), time.Minute, "CI")
		n.AgentStuck(context.Background(), AgentStuck{TaskID: "T-1"})
		n.ServerDown(context.Background(), "http://127.0.0.1:1", nil, "down")
		n.ServerBack(context.Background(), "http://127.0.0.1:1", time.Minute)
		n.HandedOver(context.Background(), "T-1", "a", "b", "ci", time.Minute)
		n.HandoverCapped(context.Background(), "T-1", 3, nil)
		if n.Test(context.Background(), "x") {
			t.Error("Test on nil reported success")
		}
	})
}

func TestEnabledWithOneChannel(t *testing.T) {
	rec := newRecorder(t, 0)

	t.Run("slack only", func(t *testing.T) {
		n := &Notifier{SlackWebhook: rec.slackURL()}
		if !n.Enabled() {
			t.Error("one URL is enough to be enabled")
		}
		before := len(rec.got())
		n.Test(context.Background(), "x")
		if got := len(rec.got()) - before; got != 1 {
			t.Errorf("posted %d times with one channel configured", got)
		}
	})

	t.Run("discord only", func(t *testing.T) {
		n := &Notifier{DiscordWebhook: rec.discordURL()}
		if !n.Enabled() {
			t.Error("one URL is enough to be enabled")
		}
	})
}

// ---- Failure is silent ---------------------------------------------------

// TestAFailingWebhookIsSwallowed is the property the whole package exists
// for: a broken webhook must never reach the dispatch loop.
func TestAFailingWebhookIsSwallowed(t *testing.T) {
	tests := []struct {
		name string
		url  func(rec *recorder) string
		code int
	}{
		{name: "a 500", url: func(r *recorder) string { return r.slackURL() }, code: 500},
		{name: "a 404", url: func(r *recorder) string { return r.slackURL() }, code: 404},
		{name: "a 403", url: func(r *recorder) string { return r.slackURL() }, code: 403},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := newRecorder(t, tt.code)
			n := &Notifier{SlackWebhook: tt.url(rec)}
			// Neither panics nor blocks; Blocked returns nothing at all.
			n.Blocked(context.Background(), "T-1", "boom")
			if n.Test(context.Background(), "x") {
				t.Errorf("Test reported success on a %d", tt.code)
			}
		})
	}

	t.Run("an unreachable host", func(t *testing.T) {
		// Port 1 on localhost: nothing listens, and the connection is
		// refused fast rather than hanging.
		n := &Notifier{SlackWebhook: "http://127.0.0.1:1/hook", Timeout: time.Second}
		n.Blocked(context.Background(), "T-1", "boom")
		if n.Test(context.Background(), "x") {
			t.Error("Test reported success against nothing")
		}
	})

	t.Run("a malformed URL", func(t *testing.T) {
		n := &Notifier{SlackWebhook: "http://[::1]:namedport/hook"}
		n.Blocked(context.Background(), "T-1", "boom")
		if n.Test(context.Background(), "x") {
			t.Error("Test reported success on a bad URL")
		}
	})
}

// TestOneChannelFailingDoesNotStopTheOther: an accept from either is an
// accept, which is what Python's `any_ok` means.
func TestOneChannelFailingDoesNotStopTheOther(t *testing.T) {
	good := newRecorder(t, 200)
	n := &Notifier{
		SlackWebhook:   "http://127.0.0.1:1/dead",
		DiscordWebhook: good.discordURL(),
		Timeout:        time.Second,
	}
	if !n.Test(context.Background(), "x") {
		t.Error("Test should report success when one channel accepted")
	}
	if got := len(good.got()); got != 1 {
		t.Errorf("the working channel received %d messages, want 1", got)
	}
}

// TestSlowWebhookTimesOut: a webhook that never answers must not hold the
// dispatch loop.
func TestSlowWebhookTimesOut(t *testing.T) {
	blocked := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		<-blocked // hang until the test lets go
	}))
	defer srv.Close()
	defer close(blocked)

	n := &Notifier{SlackWebhook: srv.URL + "/slack", Timeout: 150 * time.Millisecond}

	done := make(chan bool, 1)
	go func() { done <- n.Test(context.Background(), "x") }()

	select {
	case ok := <-done:
		if ok {
			t.Error("a hanging webhook reported success")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the notifier did not give up on a hanging webhook")
	}
}

func TestNew(t *testing.T) {
	t.Run("a configured timeout is used", func(t *testing.T) {
		n := New("s", "d", 2.5)
		if n.Timeout != 2500*time.Millisecond {
			t.Errorf("Timeout = %v, want 2.5s", n.Timeout)
		}
	})
	t.Run("zero means the default", func(t *testing.T) {
		if got := New("s", "", 0).Timeout; got != DefaultTimeout {
			t.Errorf("Timeout = %v, want %v", got, DefaultTimeout)
		}
	})
}

// A finished run's summary is posted whole, multi-line, to every channel
// (#456): unlike a block reason it is not cut to its first line.
func TestRunSummaryIsPostedWhole(t *testing.T) {
	rec := newRecorder(t, 0)
	n := New(rec.slackURL(), rec.discordURL(), 1)
	n.RunSummary(context.Background(), "Run r finished: 1 done, 1 blocked.\n\nNext:\n1. Retry B.\n")
	got := rec.got()
	if len(got) != 2 {
		t.Fatalf("posts = %d, want slack and discord", len(got))
	}
	for _, body := range got {
		if !strings.Contains(body, `orch: Run r finished: 1 done, 1 blocked.\n\nNext:\n1. Retry B.`) {
			t.Errorf("body = %s", body)
		}
	}
}

// ---- What a channel is allowed to receive --------------------------------

// Every message goes through one sender, so what an agent wrote in a reason
// cannot ping a channel: Slack's markup is escaped, and Discord is told to
// parse no mention. Links and emoji orch writes itself are neither.
func TestAMessageCannotPingTheChannel(t *testing.T) {
	const reason = "<!channel> @everyone a < b && c > d, see https://github.com/o/r/pull/42?a=1&b=2"
	sends := map[string]func(n *Notifier){
		"blocked": func(n *Notifier) { n.Blocked(context.Background(), "T-1", reason) },
		"stalled": func(n *Notifier) { n.Stalled(context.Background(), time.Minute, reason) },
		"summary": func(n *Notifier) { n.RunSummary(context.Background(), reason) },
		"agent stuck": func(n *Notifier) {
			n.AgentStuck(context.Background(), AgentStuck{TaskID: "T-1", Doing: reason})
		},
		"digest": func(n *Notifier) { n.Test(context.Background(), reason) },
		"progress": func(n *Notifier) {
			n.Progress(context.Background(), Progress{Blocked: []BlockedTask{{ID: "T-1", Reason: reason}}})
		},
	}
	const escaped = "&lt;!channel&gt; @everyone a &lt; b &amp;&amp; c &gt; d, see https://github.com/o/r/pull/42?a=1&amp;b=2"
	for name, send := range sends {
		t.Run(name, func(t *testing.T) {
			rec := newRecorder(t, 0)
			send(&Notifier{SlackWebhook: rec.slackURL(), DiscordWebhook: rec.discordURL()})
			sent := rec.got()
			if len(sent) != 2 {
				t.Fatalf("posted %d times, want 2", len(sent))
			}
			if got := messageOf(t, sent[0]); !strings.Contains(got, escaped) {
				t.Errorf("slack got %q, want it to hold %q", got, escaped)
			}
			if got := messageOf(t, sent[1]); !strings.Contains(got, reason) {
				t.Errorf("discord got %q, want the reason as it is", got)
			}
			var discord struct {
				Allowed *struct {
					Parse []string `json:"parse"`
				} `json:"allowed_mentions"`
			}
			if err := json.Unmarshal([]byte(sent[1]), &discord); err != nil {
				t.Fatal(err)
			}
			if discord.Allowed == nil || discord.Allowed.Parse == nil || len(discord.Allowed.Parse) != 0 {
				t.Errorf("discord body %s, want allowed_mentions with an empty parse list", sent[1])
			}
			if strings.Contains(sent[0], "allowed_mentions") {
				t.Errorf("slack body %s has a Discord field", sent[0])
			}
		})
	}
}

// A secret in a reason never leaves the machine: a reason is withheld, and
// so is the line of any other message that holds one. The home directory,
// which names the operator, goes too.
func TestAMessageCarriesNoSecret(t *testing.T) {
	// Assembled here so no scanner takes this file for a leak.
	secret := "ghp_" + strings.Repeat("A1b2", 9)
	t.Setenv("HOME", "/home/you")
	rec := newRecorder(t, 0)
	n := &Notifier{SlackWebhook: rec.slackURL()}
	ctx := context.Background()
	n.Blocked(ctx, "T-1", "push failed with "+secret)
	n.Progress(ctx, Progress{Blocked: []BlockedTask{{ID: "T-1", Reason: "push failed with " + secret}, {ID: "T-2", Reason: "no such file: /home/you/project/a.go"}}})
	n.RunSummary(ctx, "Run r finished.\nT-1 stopped — "+secret+"\nNext: retry")

	want := []string{
		":no_entry: orch: task `T-1` blocked — withheld: it holds a GitHub token",
		"  T-1 — withheld: it holds a GitHub token\n  T-2 — no such file: ~/project/a.go\n",
		"orch: Run r finished.\n[line withheld: it holds a GitHub token]\nNext: retry",
	}
	sent := rec.got()
	if len(sent) != len(want) {
		t.Fatalf("posted %d times, want %d", len(sent), len(want))
	}
	for i, body := range sent {
		got := messageOf(t, body)
		if strings.Contains(got, secret) || !strings.Contains(got, want[i]) {
			t.Errorf("message %d = %q, want it to hold %q and no token", i, got, want[i])
		}
	}
	if text := ProgressText(Progress{Blocked: []BlockedTask{{ID: "T-1", Reason: secret}}}); strings.Contains(text, secret) {
		t.Errorf("the run's output would hold the token: %q", text)
	}
}

// Bytes that are not UTF-8, which a CLI's output may hold, count one each.
func TestTheDiscordCutCountsInvalidBytes(t *testing.T) {
	if got := units(cutToUnits(strings.Repeat("\xff", 2500), discordMaxUnits)); got != discordMaxUnits {
		t.Errorf("cut to %d units, want %d", got, discordMaxUnits)
	}
}

// Discord refuses a message over 2,000 UTF-16 units. Any message is cut to
// it, at a line's end when it has lines; Slack gets all of it.
func TestALongMessageFitsDiscord(t *testing.T) {
	lines := strings.Repeat("a line of the summary\n", 200)
	for name, text := range map[string]string{
		"many lines":              lines,
		"one line of wide emoji":  strings.Repeat("\U0001F680", 1500),
		"exactly the limit":       strings.Repeat("x", 2000),
		"one unit over the limit": strings.Repeat("x", 1999) + "\U0001F680",
		"a short first line":      "title\n" + strings.Repeat("y", 2500),
	} {
		t.Run(name, func(t *testing.T) {
			rec := newRecorder(t, 0)
			n := &Notifier{SlackWebhook: rec.slackURL(), DiscordWebhook: rec.discordURL()}
			n.Test(context.Background(), text)
			sent := rec.got()
			if got := messageOf(t, sent[0]); got != text {
				t.Errorf("slack got %d characters of %d", len([]rune(got)), len([]rune(text)))
			}
			got := messageOf(t, sent[1])
			units := len(utf16.Encode([]rune(got)))
			if units > 2000 || !utf8.ValidString(got) || strings.ContainsRune(got, utf8.RuneError) {
				t.Errorf("discord got %d units, valid %v", units, utf8.ValidString(got))
			}
			fits := len(utf16.Encode([]rune(text))) <= 2000
			if fits != (got == text) || fits == strings.HasSuffix(got, discordCutNote) {
				t.Errorf("fits = %v, yet discord got %q", fits, truncForMsg(got))
			}
			if units < 1900 {
				t.Errorf("cut to %d units, far more than needed", units)
			}
		})
	}
}

// A webhook URL is the credential: whatever goes wrong with a POST, the log
// says which channel, which host and why, and never the URL's path. net/http
// puts the whole URL in its errors, and a redirect's Location in the reason.
func TestAFailedPostNeverLogsTheWebhookURL(t *testing.T) {
	const path = "/services/PLACEHOLDER-NOT-A-REAL-HOOK"
	status := newRecorder(t, http.StatusForbidden)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://[::1"+r.URL.Path)
		w.WriteHeader(http.StatusFound)
	}))
	t.Cleanup(redirect.Close)

	tests := []struct {
		name string
		url  string
		want []string
	}{
		{"nothing listens", "http://127.0.0.1:1" + path, []string{"channel=content", "host=127.0.0.1:1", "refused"}},
		{"a scheme http does not speak", "gopher://hooks.example" + path, []string{"host=hooks.example", "unsupported protocol scheme"}},
		{"a URL that does not parse", "http://[::1]:named" + path, []string{"bad webhook URL", "channel=content", "notifications.discord_webhook"}},
		{"a broken escape in the secret part", "http://hooks.example/%zz" + path, []string{"bad webhook URL"}},
		{"the channel refuses it", status.srv.URL + path, []string{"status=403"}},
		{"a redirect that echoes the path", redirect.URL + path, []string{"Location"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var log bytes.Buffer
			n := &Notifier{DiscordWebhook: tt.url, Timeout: 5 * time.Second,
				Log: slog.New(slog.NewTextHandler(&log, nil))}
			if n.Test(context.Background(), "x") {
				t.Fatal("Test reported success")
			}
			if strings.Contains(log.String(), "PLACEHOLDER") || strings.Contains(log.String(), "%zz") {
				t.Errorf("the log holds the webhook URL's path:\n%s", log.String())
			}
			for _, want := range tt.want {
				if !strings.Contains(log.String(), want) {
					t.Errorf("the log lacks %q:\n%s", want, log.String())
				}
			}
		})
	}
}

// A reason keeps what the operator needs to act on, and loses the value of a
// credential. `needs secret: NAME` is how orch_ask tells agents to ask for one.
func TestAReasonLosesCredentialsAndKeepsItsWords(t *testing.T) {
	aws := "wJalrXUtnFEMI/K7MDENG/" + "bPxRfiCYzz9"
	for _, tt := range []struct{ name, reason, want string }{
		// What an operator has to read.
		{"the variable to set", "needs secret: STRIPE_API_KEY in .env", ""},
		{"a variable with digits", "needs secret: `S3_KEY_V2_PROD` in .env", ""},
		{"a variable reference", "token=${GITHUB_TOKEN_V2} is empty", ""},
		{"a password's variable", "needs password: DB_PASSWORD in .env", ""},
		{"a secret key's variable", "needs secret: STRIPE_SECRET_KEY in .env", ""},
		{"a secret key set from a variable", "SECRET_KEY=${DJANGO_SECRET_KEY} is empty", ""},
		{"prose after a secret key", "Missing SECRET_KEY: set it in .env", ""},
		{"prose after a secret key base", "SECRET_KEY_BASE: run `rails secret` to make one", ""},
		{"prose after the key", "Missing API_KEY: set it in .env", ""},
		{"a parser error", "Unexpected token: '}' at src/app.ts:14", ""},
		{"a parser error at a file", "Unexpected token: src/v2/app1.ts:14:3", ""},
		{"a file", "bad private_key: ./keys/deploy2024.pem not found", ""},
		{"a password in a sentence", "Wrong password: user admin cannot log in", ""},
		{"a digest line of a phase", "Reset password: 3/5 — ETA 2026-12-24", ""},
		{"an accented sentence", "password: não pode ser vazio", ""},
		{"a variable without an underscore", "needs password: PGPASSWORD", ""},
		{"a path without an extension", "private_key: ~/.ssh/id_ed25519 not found", ""},
		{"a system path", "secret: /etc/ssl/private/app1 is not readable", ""},
		{"a resource name with digits", "needs secret: stripe-webhook-v2 in the vault", ""},
		{"a flag that is missing", "run it again with --token STRIPE_API_KEY", ""},
		{"a name that starts like a key", "sk-learn-pipeline-with-a-very-long-kebab-name-here failed", ""},
		{"an empty value", `password="" is not allowed`, ""},
		// What must not leave.
		{"a short password", "login failed with password=hunter2", "login failed with password=[redacted]"},
		{"a password without digits", "password=correcthorse was refused", "password=[redacted] was refused"},
		{"a password in YAML", "db.password: correcthorse", "db.password: [redacted]"},
		{"a password with a digit after a colon", "password: hunter2 was refused", "password: [redacted] was refused"},
		{"a quoted password", "PASSWD='correct horse' failed", "PASSWD=[redacted] failed"},
		{"a token", "api_key=abc123def456, retrying", "api_key=[redacted], retrying"},
		{"a token after a colon", "Invalid token: abc123def456", "Invalid token: [redacted]"},
		{"a quoted token", `secret = "abc123def456" rejected`, `secret = [redacted] rejected`},
		{"an AWS secret, which has slashes", "aws_secret_access_key=" + aws, "aws_secret_access_key=[redacted]"},
		{"a Django secret key", "SECRET_KEY = 'django-insecure-abc123def456'", "SECRET_KEY = [redacted]"},
		{"a Stripe secret key", "STRIPE_SECRET_KEY: abc123def456 was refused", "STRIPE_SECRET_KEY: [redacted] was refused"},
		{"a Rails secret key base", "SECRET_KEY_BASE=abc123def456", "SECRET_KEY_BASE=[redacted]"},
		{"a password that is a common word in capitals", "password=PASSWORD123", "password=[redacted]"},
		{"a slash first, as base64 may", "secret: /9fA" + aws, "secret: [redacted]"},
		{"a base32 secret", "secret=JBSWY3DPEHPK3PXP", "secret=[redacted]"},
		{"JSON", `body {"token":"abc123def456","password":"correcthorse","user":"ana"}`,
			`body {"token":[redacted],"password":[redacted],"user":"ana"}`},
		{"a pair behind a key that is prose", "needs secret: password=correcthorse", "needs secret: password=[redacted]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if tt.want == "" {
				tt.want = tt.reason
			}
			rec := newRecorder(t, 0)
			n := &Notifier{DiscordWebhook: rec.discordURL()}
			n.Blocked(context.Background(), "T-1", tt.reason)
			n.RunSummary(context.Background(), tt.reason)
			sent := rec.got()
			if got, want := messageOf(t, sent[0]), ":no_entry: orch: task `T-1` blocked — "+tt.want; got != want {
				t.Errorf("blocked sent %q\nwant %q", got, want)
			}
			if got, want := messageOf(t, sent[1]), "orch: "+tt.want; got != want {
				t.Errorf("summary sent %q\nwant %q", got, want)
			}
		})
	}
}

// Every message is cleaned by the one sender, whatever words it: home paths,
// credential pairs and tokens, on any of its lines.
func TestEveryMessageIsCleaned(t *testing.T) {
	t.Setenv("HOME", "/home/you")
	// Assembled here so no scanner takes this file for a leak.
	token := "glpat-" + strings.Repeat("A1b2", 5)
	const text = "see /home/you/app/a.go password=hunter2"
	dirty := text + " " + token
	const clean = "see ~/app/a.go password=[redacted] [redacted]"
	for name, send := range map[string]func(ctx context.Context, n *Notifier){
		"blocked":    func(ctx context.Context, n *Notifier) { n.Blocked(ctx, "T-1", dirty) },
		"stalled":    func(ctx context.Context, n *Notifier) { n.Stalled(ctx, time.Minute, dirty) },
		"ci blocked": func(ctx context.Context, n *Notifier) { n.CIBlocked(ctx, "T-1", dirty, 3) },
		"summary":    func(ctx context.Context, n *Notifier) { n.RunSummary(ctx, "Run r finished.\n"+dirty+"\nNext:") },
		"budget":     func(ctx context.Context, n *Notifier) { n.BudgetAlert(ctx, budget.Alert{Provider: dirty}) },
		"agent stuck": func(ctx context.Context, n *Notifier) {
			n.AgentStuck(ctx, AgentStuck{TaskID: "T-1", Doing: dirty})
		},
		"digest and test": func(ctx context.Context, n *Notifier) {
			n.Test(ctx, DigestText("1 of 2 done.", []Milestone{{Name: dirty, Total: 2}}))
		},
		"progress": func(ctx context.Context, n *Notifier) {
			n.Progress(ctx, Progress{Blocked: []BlockedTask{{ID: "T-1", Reason: dirty}}})
		},
	} {
		t.Run(name, func(t *testing.T) {
			rec := newRecorder(t, 0)
			send(context.Background(), &Notifier{SlackWebhook: rec.slackURL(), DiscordWebhook: rec.discordURL()})
			for _, body := range rec.got() {
				if got := messageOf(t, body); !strings.Contains(got, clean) || strings.Contains(got, "hunter2") || strings.Contains(got, "/home/you") {
					t.Errorf("sent %q, want it to hold %q", got, clean)
				}
			}
			if len(rec.got()) != 2 {
				t.Errorf("posted %d times, want 2", len(rec.got()))
			}
		})
	}
}

// ---- Failures and supervision (F29) --------------------------------------

// sentText is the one message send posted to Discord.
func sentText(t *testing.T, send func(n *Notifier)) string {
	t.Helper()
	rec := newRecorder(t, 0)
	send(&Notifier{DiscordWebhook: rec.discordURL()})
	sent := rec.got()
	if len(sent) != 1 {
		t.Fatalf("posted %d times, want 1", len(sent))
	}
	return messageOf(t, sent[0])
}

func TestServerDownMessage(t *testing.T) {
	routes := []string{"pi/qwen-local", "pi/devstral"}
	for reason, problem := range map[string]string{
		"down":    "is not answering",
		"key":     "rejects the key",
		"failing": "keeps failing",
	} {
		t.Run(reason, func(t *testing.T) {
			want := ":electric_plug: orch: model server `http://127.0.0.1:8080` " + problem +
				"; tasks of `pi/qwen-local`, `pi/devstral` wait for it"
			got := sentText(t, func(n *Notifier) {
				n.ServerDown(context.Background(), "http://127.0.0.1:8080", routes, reason)
			})
			if got != want {
				t.Errorf("sent\n  %q\nwant\n  %q", got, want)
			}
		})
	}
}

func TestServerBackMessage(t *testing.T) {
	want := ":white_check_mark: orch: model server `https://models.test` answers again after 2m5s"
	got := sentText(t, func(n *Notifier) {
		n.ServerBack(context.Background(), "https://models.test", 2*time.Minute+5*time.Second+300*time.Millisecond)
	})
	if got != want {
		t.Errorf("sent\n  %q\nwant\n  %q", got, want)
	}
}

func TestHandedOverMessage(t *testing.T) {
	for cause, why := range map[string]string{
		"verify":  "its checks kept failing",
		"failed":  "it kept failing",
		"timeout": "it ran out of time",
		"stalled": "it went silent",
		"looping": "it was repeating the same call",
		"ci":      "its CI kept failing",
	} {
		t.Run(cause, func(t *testing.T) {
			want := ":arrow_right: orch: task `F1.T3` goes from `pi/qwen-local` to `claude/sonnet`: " + why + " after 10m12s"
			got := sentText(t, func(n *Notifier) {
				n.HandedOver(context.Background(), "F1.T3", "pi/qwen-local", "claude/sonnet", cause, 612*time.Second)
			})
			if got != want {
				t.Errorf("sent\n  %q\nwant\n  %q", got, want)
			}
		})
	}
}

func TestHandoverCappedMessage(t *testing.T) {
	want := ":octagonal_sign: orch: hand-over cap reached (3 in this run): task `F1.T3` is blocked and the run starts no more tasks. " +
		"Handed over: `F1.T1`, `F1.T2`. A new `orch run` goes on"
	if got := sentText(t, func(n *Notifier) {
		n.HandoverCapped(context.Background(), "F1.T3", 3, []string{"F1.T1", "F1.T2", "F1.T1"})
	}); got != want {
		t.Errorf("sent\n  %q\nwant\n  %q", got, want)
	}
}

// A name comes from a file a person or an agent wrote, and a server address
// may hold a key: neither adds a line, closes its backticks or says more of
// the server than where it is.
func TestSupervisionMessagesCleanWhatTheyName(t *testing.T) {
	const id = "F1.T3`\n<!channel> second line"
	const server = "http://user:hunter2@10.0.0.5:8080/v1/abc?key=xyz\nsecond line"
	ctx := context.Background()
	for _, tt := range []struct {
		name string
		send func(n *Notifier)
		want string
	}{
		{"server down", func(n *Notifier) { n.ServerDown(ctx, server, []string{id}, "down") },
			":electric_plug: orch: model server `http://10.0.0.5:8080` is not answering; tasks of `F1.T3` wait for it"},
		{"server back", func(n *Notifier) { n.ServerBack(ctx, server, time.Second) },
			":white_check_mark: orch: model server `http://10.0.0.5:8080` answers again after 1s"},
		{"an address that is none", func(n *Notifier) { n.ServerBack(ctx, "/Users/someone/sock", time.Second) },
			":white_check_mark: orch: model server `unknown` answers again after 1s"},
		{"handed over", func(n *Notifier) { n.HandedOver(ctx, id, id, id, "failed", time.Second) },
			":arrow_right: orch: task `F1.T3` goes from `F1.T3` to `F1.T3`: it kept failing after 1s"},
		{"capped", func(n *Notifier) { n.HandoverCapped(ctx, id, 1, []string{id}) },
			":octagonal_sign: orch: hand-over cap reached (1 in this run): task `F1.T3` is blocked and the run starts no more tasks. " +
				"Handed over: `F1.T3`. A new `orch run` goes on"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := sentText(t, tt.send); got != tt.want {
				t.Errorf("sent\n  %q\nwant\n  %q", got, tt.want)
			}
		})
	}
}

// After a red CI no attempt is running, so there is no time to say.
func TestHandedOverWithNoTimeSaysNone(t *testing.T) {
	want := ":arrow_right: orch: task `F1.T3` goes from `a` to `b`: its CI kept failing"
	if got := sentText(t, func(n *Notifier) { n.HandedOver(context.Background(), "F1.T3", "a", "b", "ci", 0) }); got != want {
		t.Errorf("sent\n  %q\nwant\n  %q", got, want)
	}
}
