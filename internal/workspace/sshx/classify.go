package sshx

import (
	"bytes"
	"net/url"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// sshFailureStatus is the exit status ssh reserves for its own failures
// (ssh(1): "ssh exits with the exit status of the remote command or with 255
// if an error occurred"). Any other status is the remote command's.
const sshFailureStatus = 255

// detailCap bounds ssh.failed's detail, in bytes: it is the last stderr line,
// never more, and a line that long is not a message anyone reads to the end.
const detailCap = 300

// A rule maps one of ssh's own messages (fixed English text; ssh runs with no
// locale variable, SSHEnv, so the strerror words in them are the C ones) to
// its code. The patterns are OpenSSH's format strings, anchored on the words
// ssh writes itself rather than on anything a host or a resolver can put in
// the line, so a message that merely mentions the words does not match.
type rule struct {
	code string
	text string // the English sentence; the page translates the code
	re   *regexp.Regexp
}

// rules are tried in order and the first match wins. The order only matters
// where one capture can carry two messages: a changed key also prints "Host
// key verification failed.", which belongs to no rule on its own.
var rules = []rule{
	{
		// sshconnect.c: "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!"
		code: "ssh.host_key_changed",
		text: "the host key of %s has changed since it was recorded in known_hosts",
		re:   regexp.MustCompile(`REMOTE HOST IDENTIFICATION HAS CHANGED`),
	},
	{
		// sshconnect.c: "No %s host key is known for %.200s and you have
		// requested strict checking."
		code: "ssh.host_key_unknown",
		text: "no host key is known for %s; connect once with ssh to check and accept it",
		re:   regexp.MustCompile(`(?m)^No \S+ host key is known for .* and you have requested strict checking\.`),
	},
	{
		// sshconnect2.c: "%s@%s: Permission denied (%s)." after the last
		// method, and "Permission denied, please try again." between tries.
		code: "ssh.auth_refused",
		text: "%s refused the login",
		re:   regexp.MustCompile(`: Permission denied \([^)]*\)\.|(?m)^Permission denied, please try again\.`),
	},
	{
		// ssh.c: "%s: Could not resolve hostname %.100s: %s"
		code: "ssh.dns",
		text: "could not resolve the host name %s",
		re:   regexp.MustCompile(`Could not resolve hostname `),
	},
	{
		// sshconnect.c: "ssh: connect to host %s port %s: %s" with
		// ETIMEDOUT's strerror (macOS "Operation timed out", Linux
		// "Connection timed out"), and ssh_exchange_identification's
		// "Connection timed out during banner exchange".
		code: "ssh.timeout",
		text: "the connection to %s timed out",
		re:   regexp.MustCompile(`(?m)^ssh: connect to host .*: (Operation|Connection) timed out$|Connection timed out during banner exchange`),
	},
	{
		// sshconnect.c's connect line with ECONNREFUSED, EHOSTUNREACH or
		// ENETUNREACH.
		code: "ssh.unreachable",
		text: "%s could not be reached",
		re:   regexp.MustCompile(`(?m)^ssh: connect to host .*: (Connection refused|No route to host|Network is unreachable)$`),
	},
}

// Tailscale SSH's check mode writes, on the session's stderr, "# To
// authenticate, visit: https://login.tailscale.com/a/…" and waits for the
// person to approve in a browser. The URL is not a secret (arch C7).
var approvalRe = regexp.MustCompile(`To authenticate, visit:\s*(https://\S+)`)

// ApprovalURL is the approval URL of a Tailscale SSH check-mode line, as the
// dialer reads stderr while ssh still runs; "" when line carries none, or the
// URL is not an https URL with a host.
func ApprovalURL(line string) string {
	m := approvalRe.FindStringSubmatch(line)
	if m == nil {
		return ""
	}
	u, err := url.Parse(m[1])
	if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
		return ""
	}
	return u.String()
}

// Classify reads how an ssh to host ended: status is ssh's exit status and
// stderr what it wrote, run with SSHEnv (FR-6, FR-9).
//
// url is the Tailscale check-mode approval URL when stderr carries one,
// whatever the status. err is nil unless status is 255, ssh's own failure:
// then it is a *workspace.Coded, one of ssh.auth_refused, ssh.host_key_unknown,
// ssh.host_key_changed, ssh.dns, ssh.unreachable or ssh.timeout with {host},
// else ssh.failed whose {detail} is stderr's last line and nothing more (an
// unclassified failure shows what ssh said rather than a wrong reason).
func Classify(status int, stderr []byte, host string) (approvalURL string, err error) {
	for _, line := range strings.Split(string(stderr), "\n") {
		if u := ApprovalURL(line); u != "" {
			approvalURL = u
			break
		}
	}
	if status != sshFailureStatus {
		return approvalURL, nil
	}
	text := string(stderr)
	for _, r := range rules {
		if r.re.MatchString(text) {
			return approvalURL, workspace.NewCoded(r.code, "ssh: "+strings.Replace(r.text, "%s", host, 1), "host", host)
		}
	}
	detail := lastLine(stderr)
	msg := "ssh failed"
	if detail != "" {
		msg += ": " + detail
	}
	return approvalURL, workspace.NewCoded("ssh.failed", msg, "detail", detail)
}

// promptRe finds where a prompt ends on a line: OpenSSH's own ("Enter
// passphrase for key '…': ", "user@host's password: ", "Verification code: ",
// "Enter PIN for …: ") and the keyboard-interactive ones a server sends.
// Whatever follows it on the same line would be an answer, so it never
// reaches a detail.
var promptRe = regexp.MustCompile(`(?i)\b(password|passphrase|passcode|pin|verification code|one-time code|otp|token)\b[^:\n]*:`)

// lastLine is stderr's last non-blank line, cut after a prompt so a typed
// answer cannot follow it out, stripped of control characters (a server's
// banner can carry escapes) and capped at detailCap bytes on a rune boundary.
func lastLine(stderr []byte) string {
	lines := bytes.Split(stderr, []byte("\n"))
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.Map(func(r rune) rune {
			if r == utf8.RuneError || unicode.IsControl(r) {
				return -1
			}
			return r
		}, string(lines[i]))
		if loc := promptRe.FindStringIndex(line); loc != nil {
			line = line[:loc[1]]
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(line) > detailCap {
			cut := detailCap
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			line = line[:cut] + "…"
		}
		return line
	}
	return ""
}
