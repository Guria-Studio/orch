// Package notify POSTs short messages to Slack and Discord webhooks.
//
// Port of orchestrator/notifications.py. Two properties are load-bearing and
// both come straight from that file's own reasoning:
//
//   - **Best effort, always.** A broken webhook must never surface into the
//     dispatch loop. The goal is "the operator does not have to babysit the
//     dashboard", not "add another way for a run to die". Every method except
//     Test swallows its errors.
//   - **Disabled is the default.** An empty URL disables that channel, and a
//     Notifier with no channels is a working no-op — safe to build and call
//     unconditionally from the engine, which is exactly how the engine uses
//     it.
//
// The event log remains the source of truth for what happened; these are a
// side channel.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/findings"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/pyfmt"
)

// DefaultTimeout is Python's `notifications.timeout_s` default.
const DefaultTimeout = 5 * time.Second

// reasonMaxChars is how much of a block reason reaches the channel. Python
// takes the first line and truncates to 200 characters: a webhook message is
// a nudge, and a pasted traceback in a team channel is noise.
const reasonMaxChars = 200

// Notifier posts to whichever channels are configured.
//
// The zero value is a valid disabled notifier, so a caller that never
// configured one does not need a nil check.
type Notifier struct {
	SlackWebhook   string
	DiscordWebhook string
	Timeout        time.Duration

	// Client is the HTTP client. Nil uses a client with Timeout.
	Client *http.Client
	// Log receives the best-effort failures. Nil uses slog's default.
	Log *slog.Logger
}

// New builds a Notifier from the three config values.
func New(slackWebhook, discordWebhook string, timeoutSeconds float64) *Notifier {
	timeout := DefaultTimeout
	if timeoutSeconds > 0 {
		timeout = time.Duration(timeoutSeconds * float64(time.Second))
	}
	return &Notifier{
		SlackWebhook:   slackWebhook,
		DiscordWebhook: discordWebhook,
		Timeout:        timeout,
	}
}

// Enabled reports whether at least one channel is configured.
func (n *Notifier) Enabled() bool {
	if n == nil {
		return false
	}
	return n.SlackWebhook != "" || n.DiscordWebhook != ""
}

// Blocked announces a task the dispatch loop gave up on.
//
// Only the reason's first line is sent, truncated — see reasonMaxChars. An
// empty reason becomes "unknown", because a message that just says a task is
// blocked tells the reader nothing they can act on.
func (n *Notifier) Blocked(ctx context.Context, taskID, reason string) {
	n.send(ctx, fmt.Sprintf(":no_entry: orch: task `%s` blocked — %s",
		taskID, firstLine(reason, reasonMaxChars)))
}

// RunSummary posts a finished run's summary (receipt.Summary's text), all of
// it: what was built, why each blocked task stopped and what to do next. The
// summary cuts its reasons, so its caller words it with CleanReason.
func (n *Notifier) RunSummary(ctx context.Context, text string) {
	n.send(ctx, "orch: "+strings.TrimSpace(text))
}

// CIBlocked announces a task blocked because CI kept failing.
func (n *Notifier) CIBlocked(ctx context.Context, taskID, prURL string, attempts int) {
	tail := ""
	if prURL != "" {
		tail = " (" + prURL + ")"
	}
	n.send(ctx, fmt.Sprintf(":warning: orch: task `%s` blocked after %d CI attempt(s)%s",
		taskID, attempts, tail))
}

// Stalled announces a run that has made no progress for stalledFor, and what
// it is waiting on, cut like a block reason. Go only: Python never noticed a
// stall (#255).
func (n *Notifier) Stalled(ctx context.Context, stalledFor time.Duration, waitingOn string) {
	n.send(ctx, fmt.Sprintf(":hourglass: orch: no progress for %s — waiting on %s",
		stalledFor, firstLine(waitingOn, reasonMaxChars)))
}

// AgentStuck is a running attempt the agent watch thinks is stuck (Go only).
type AgentStuck struct {
	TaskID, Model string
	// Doing is the tool call the agent last made, or the one it repeats, as
	// its log has it; "" when not known.
	Doing string
	// For is how long it has been silent, or, when Looping, how long the
	// attempt has run.
	For     time.Duration
	Looping bool
}

// AgentStuck announces an attempt that looks stalled or looping, with the
// command that stops it and what that command does without --hold. Doing comes from an agent's log, so it is cleaned and
// cut like a block reason.
func (n *Notifier) AgentStuck(ctx context.Context, a AgentStuck) {
	icon, how, lead := ":hourglass:", "silent", ", last doing: "
	if a.Looping {
		icon, how, lead = ":repeat:", "repeating the same call", ": "
	}
	doing := ""
	if strings.TrimSpace(a.Doing) != "" {
		doing = lead + firstLine(a.Doing, reasonMaxChars)
	}
	n.send(ctx, fmt.Sprintf("%s orch: task `%s` (%s) looks stuck: %s for %s%s — stop it with `orch task stop --id %s` (without `--hold` the task is dispatched again at once)",
		icon, a.TaskID, a.Model, how, a.For.Round(time.Second), doing, a.TaskID))
}

// ServerDown announces a model server whose routes' tasks now wait for it
// (Go only, as the three below). reason is `down`, `key` or `failing`.
func (n *Notifier) ServerDown(ctx context.Context, server string, routes []string, reason string) {
	problem := "is not answering"
	switch reason {
	case "key":
		problem = "rejects the key"
	case "failing":
		problem = "keeps failing"
	}
	names := make([]string, len(routes))
	for i, r := range routes {
		names[i] = quoted(r)
	}
	n.send(ctx, fmt.Sprintf(":electric_plug: orch: model server %s %s; tasks of %s wait for it",
		quotedServer(server), problem, strings.Join(names, ", ")))
}

// ServerBack announces a model server that answers again.
func (n *Notifier) ServerBack(ctx context.Context, server string, waited time.Duration) {
	n.send(ctx, fmt.Sprintf(":white_check_mark: orch: model server %s answers again after %s",
		quotedServer(server), waited.Round(time.Second)))
}

// HandedOver announces a task that goes to another route: from which, to
// which, why and how long the attempt had run. A cause with no words of its
// own, as the third-attempt escalation's, reads as a failure.
func (n *Notifier) HandedOver(ctx context.Context, task, from, to, cause string, after time.Duration) {
	why := "it kept failing"
	switch cause {
	case "verify":
		why = "its checks kept failing"
	case "timeout":
		why = "it ran out of time"
	case "stalled":
		why = "it went silent"
	case "looping":
		why = "it was repeating the same call"
	case "ci":
		why = "its CI kept failing"
	}
	// A hand-over with no attempt running, as after a red CI, has no time.
	if after >= time.Second/2 {
		why += " after " + after.Round(time.Second).String()
	}
	n.send(ctx, fmt.Sprintf(":arrow_right: orch: task %s goes from %s to %s: %s",
		quoted(task), quoted(from), quoted(to), why))
}

// HandoverCapped announces the run's cap on hand-overs: task stays where it
// was, blocked, and nothing else starts.
func (n *Notifier) HandoverCapped(ctx context.Context, task string, count int, handed []string) {
	var names []string
	for _, id := range handed {
		if name := quoted(id); !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	text := fmt.Sprintf(":octagonal_sign: orch: hand-over cap reached (%d in this run): task %s is blocked and the run starts no more tasks",
		count, quoted(task))
	if len(names) > 0 {
		text += ". Handed over: " + strings.Join(names, ", ") + ". A new `orch run` goes on"
	}
	n.send(ctx, text)
}

// quoted is a name in backticks. Names come from files people and agents
// write, so it is cleaned and cut like a block reason, and holds no backtick
// that would end the quoting.
func quoted(name string) string {
	return "`" + strings.ReplaceAll(firstLine(name, reasonMaxChars), "`", "") + "`"
}

// quotedServer is a model server as a channel may see it: scheme, host and
// port. Its user, path and query may hold a key, so anything that does not
// read as an http(s) address is not shown at all.
func quotedServer(server string) string {
	server, _, _ = strings.Cut(strings.TrimSpace(server), "\n")
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return quoted("")
	}
	return quoted(u.Scheme + "://" + u.Host)
}

// BudgetAlert announces a provider whose budget window is near its cap, or
// has reached it and is deferring tasks. The engine decides when; this only
// words it.
func (n *Notifier) BudgetAlert(ctx context.Context, a budget.Alert) {
	n.send(ctx, BudgetAlertText(a))
}

// BudgetAlertText is the message BudgetAlert sends, exported so
// `orch notify test --budget` can preview it without a run.
func BudgetAlertText(a budget.Alert) string {
	usage := fmt.Sprintf("%s of %s tokens in its %s window",
		pyfmt.Commas(int64(a.TokensUsed)), pyfmt.Commas(int64(a.Cap)), windowText(a.WindowHours))
	if a.Estimated {
		usage += ", part of it estimated"
	}
	var b strings.Builder
	if a.Level == budget.AlertCapped {
		fmt.Fprintf(&b, ":octagonal_sign: orch: %s reached its budget cap (%s). New %s dispatches wait",
			a.Provider, usage, a.Provider)
		if !a.ResetAt.IsZero() {
			fmt.Fprintf(&b, " until about %s", a.ResetAt.UTC().Format("2006-01-02 15:04 UTC"))
		}
		b.WriteString(".")
	} else {
		fmt.Fprintf(&b, ":warning: orch: %s is at %.0f%% of its budget cap (%s).",
			a.Provider, a.PctOfCap, usage)
	}
	if a.Waiting > 0 {
		fmt.Fprintf(&b, " %d task(s) waiting.", a.Waiting)
	}
	return b.String()
}

// windowText spells a window length the way budgets.yaml does: whole hours
// as "5h", anything else with its fraction.
func windowText(hours float64) string {
	if hours == float64(int64(hours)) {
		return fmt.Sprintf("%dh", int64(hours))
	}
	return fmt.Sprintf("%gh", hours)
}

// Test sends a one-off message and reports whether any channel accepted it.
//
// The one method that answers rather than swallowing: `orch notify test`
// exists so an operator finds out their webhook is wrong before a run depends
// on it, which needs a real exit code.
func (n *Notifier) Test(ctx context.Context, message string) bool {
	if message == "" {
		message = "orch: notifier test"
	}
	return n.send(ctx, message)
}

// CleanReason is a reason's first line made fit for a channel, whole: an agent
// or a CLI wrote it, so one that holds a known secret is withheld, and the
// rest goes through findings.RedactMessage. Whoever cuts a reason does it to
// this: a cut token is one no pattern knows.
func CleanReason(reason string) string {
	reason = strings.TrimSpace(reason)
	if i := strings.IndexAny(reason, "\n\r"); i >= 0 {
		reason = reason[:i]
	}
	if what := guard.Secret(reason); what != "" {
		return "withheld: it holds " + what
	}
	return findings.RedactMessage(reason)
}

// firstLine is Python's `(reason or "unknown").strip().splitlines()[0][:200]`,
// with maxChars for the 200, of a reason made fit for a channel (CleanReason).
//
// The truncation counts characters, not bytes: Python slices a str, and a
// reason with an accent or an em dash in it would otherwise be cut mid-rune.
func firstLine(reason string, maxChars int) string {
	if strings.TrimSpace(reason) == "" {
		return "unknown"
	}
	r := []rune(CleanReason(reason))
	if len(r) > maxChars {
		r = r[:maxChars]
	}
	return string(r)
}

// discordMaxUnits is the longest `content` Discord accepts, in UTF-16 units:
// it refuses a longer message whole. discordCutNote ends one cut to fit.
const (
	discordMaxUnits = 2000
	discordCutNote  = "\n… (cut: Discord takes 2,000 characters)"
)

// payload is one channel's request: its URL, the config key that sets it and
// the body shape it wants.
//
// Slack takes {"text": ...}; Discord takes {"content": ...}.
type payload struct {
	url   string
	key   string
	field string
	// maxUnits is the longest message the channel takes, in UTF-16 units; 0
	// is no limit a message of orch's comes near.
	maxUnits int
}

func (n *Notifier) payloads() []payload {
	var out []payload
	if n.SlackWebhook != "" {
		out = append(out, payload{url: n.SlackWebhook, key: "notifications.slack_webhook", field: "text"})
	}
	if n.DiscordWebhook != "" {
		out = append(out, payload{url: n.DiscordWebhook, key: "notifications.discord_webhook", field: "content", maxUnits: discordMaxUnits})
	}
	return out
}

// slackEscaper is Slack's own three escapes: without them `<!channel>` in a
// message is a ping. orch writes its links bare, so none needs the brackets.
var slackEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")

// body is text as the channel takes it. What agents and CLIs wrote is in
// there, so here, for every message: no secret, no home path, no ping, and no
// longer than the channel accepts.
func (p payload) body(text string) map[string]any {
	text = findings.RedactMessage(withholdSecrets(text))
	if p.maxUnits > 0 {
		return map[string]any{
			p.field:            cutToUnits(text, p.maxUnits),
			"allowed_mentions": map[string]any{"parse": []string{}},
		}
	}
	return map[string]any{p.field: slackEscaper.Replace(text)}
}

// withholdSecrets replaces every line holding a known secret format.
func withholdSecrets(text string) string {
	if guard.Secret(text) == "" {
		return text
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if what := guard.Secret(line); what != "" {
			lines[i] = "[line withheld: it holds " + what + "]"
		}
	}
	return strings.Join(lines, "\n")
}

// units is text's length as Discord counts it: UTF-16 units, so an emoji
// outside the basic plane is two.
func units(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

// cutToUnits is text in at most limit units: whole, or cut with a note, at the
// end of a line when that keeps at least half and of a character otherwise.
func cutToUnits(text string, limit int) string {
	if units(text) <= limit {
		return text
	}
	room := limit - units(discordCutNote)
	end := 0
	for i, r := range text {
		if room -= utf16.RuneLen(r); room < 0 {
			end = i
			break
		}
	}
	if nl := strings.LastIndexByte(text[:end], '\n'); nl > end/2 {
		end = nl
	}
	return text[:end] + discordCutNote
}

// send POSTs text to every configured channel and reports whether any
// accepted it. A notifier with no channels returns false without doing
// anything, which is what makes an unconfigured project free.
func (n *Notifier) send(ctx context.Context, text string) bool {
	return n.sendEach(ctx, func(payload) string { return text })
}

// sendEach is send for a message that is worded for the channel it goes to.
func (n *Notifier) sendEach(ctx context.Context, word func(p payload) string) bool {
	if n == nil {
		return false
	}
	anyOK := false
	for _, p := range n.payloads() {
		if n.post(ctx, p, word(p)) {
			anyOK = true
		}
	}
	return anyOK
}

func (n *Notifier) post(ctx context.Context, p payload, text string) bool {
	body, err := json.Marshal(p.body(text))
	if err != nil {
		// Strings cannot fail to marshal; this is here so the error is not
		// silently dropped rather than because it can happen.
		n.logger().Warn("notifier: could not encode the payload", "err", err)
		return false
	}

	timeout := n.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, p.url, bytes.NewReader(body))
	if err != nil {
		// Not err: it quotes the URL, and the parser's reason a piece of it.
		n.logger().Warn("notifier: bad webhook URL; check it in config.yaml",
			"channel", p.field, "key", p.key)
		return false
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := n.client(timeout).Do(req)
	if err != nil {
		// Best effort: the run carries on. The host and the reason are
		// logged, never the URL — a webhook URL IS the credential, and a log
		// line is a place it should not end up.
		n.logger().Warn("notifier: POST failed",
			"channel", p.field, "host", req.URL.Host, "err", postError(err, req.URL))
		return false
	}
	defer func() { _ = resp.Body.Close() }()

	// Slack answers 200 with the body "ok"; Discord answers 204. Any 2xx is
	// an accept.
	ok := resp.StatusCode >= 200 && resp.StatusCode < 300
	if !ok {
		n.logger().Warn("notifier: channel rejected the message",
			"channel", p.field, "status", resp.StatusCode)
	}
	return ok
}

// postError is why a POST to u failed, without u. net/http wraps every
// failure in a *url.Error, whose text starts with the whole URL; the path is
// taken out of what is left too, since a redirect that does not parse is
// quoted there and may echo it.
func postError(err error, u *url.URL) string {
	var wrapped *url.Error
	for errors.As(err, &wrapped) {
		err = wrapped.Err
	}
	text := err.Error()
	for _, secret := range []string{u.RequestURI(), u.EscapedPath(), u.Path} {
		if len(secret) > 1 {
			text = strings.ReplaceAll(text, secret, "/[redacted]")
		}
	}
	return text
}

func (n *Notifier) client(timeout time.Duration) *http.Client {
	if n.Client != nil {
		return n.Client
	}
	return &http.Client{Timeout: timeout}
}

func (n *Notifier) logger() *slog.Logger {
	if n.Log != nil {
		return n.Log
	}
	return slog.Default()
}
