package doctor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

// probeTimeout caps every CLI probe this file runs — CHECKLIST rule 18.
// Python's own default is 5s (_PROBE_TIMEOUT_S); kept identical so a CLI
// this diagnoses as "hung" under Python is diagnosed the same way here.
const probeTimeout = 5 * time.Second

// knownBackends is probed when tasks.json references no routable model
// (fresh scaffold, empty file) — gemini/agy are deliberately excluded here
// (only probed when a task actually routes to one), matching
// _KNOWN_BACKENDS's own comment: an operator without those optional CLIs
// installed should not get spurious `error` findings on a fresh project.
var knownBackends = []string{"claude", "codex", "opencode"}

// ReferencedBackends returns the backend names tasks actually route to via
// r, sorted; falls back to knownBackends when none resolve. Ports
// _referenced_backends.
func ReferencedBackends(tasks []model.Task, r router.Router) []string {
	used := map[string]bool{}
	for _, t := range tasks {
		if entry, ok := r[t.Model]; ok {
			used[string(entry.Backend)] = true
		}
	}
	if len(used) == 0 {
		out := append([]string(nil), knownBackends...)
		sort.Strings(out)
		return out
	}
	out := make([]string, 0, len(used))
	for b := range used {
		out = append(out, b)
	}
	sort.Strings(out)
	return out
}

// CheckBackends probes presence, version, and a cheap auth signal for each
// name in backends. Ports check_backends, minus its ThreadPoolExecutor
// concurrency (Go's test suite and CLI both tolerate probing sequentially;
// with a 5s cap per probe and normally 3-5 backends, the worst case is
// still well under what an interactive `orch doctor` run should feel like
// — parallelizing is a straightforward follow-up, not a behavior change,
// if that ever proves wrong in practice).
func CheckBackends(backends []string) []Check {
	var out []Check
	for _, name := range backends {
		// acp is orch's own bridge; its agents are CheckACPCommands'.
		if name == string(model.BackendACP) {
			out = append(out, Check{Name: "backend.acp", Status: StatusOK, Detail: "orch's own bridge (`orch acp run`)"})
			continue
		}
		path, err := exec.LookPath(name)
		if err != nil {
			out = append(out, Check{
				Name:        "backend." + name,
				Status:      StatusError,
				Detail:      name + " not on PATH",
				Remediation: "Install " + name + " and ensure it's on your $PATH.",
			})
			out = append(out, authCheck(name, false))
			continue
		}
		ok, detail := ProbeVersion(name)
		if ok {
			out = append(out, Check{
				Name:   "backend." + name,
				Status: StatusOK,
				Detail: detail + " at " + path,
			})
		} else {
			out = append(out, Check{
				Name:        "backend." + name,
				Status:      StatusError,
				Detail:      detail,
				Remediation: "Verify " + name + " is installed correctly and on PATH.",
			})
		}
		out = append(out, authCheck(name, true))
	}
	return out
}

// ProbeVersion runs `<cli> --version` and reports (ok, first line of
// output). Ports _probe_version.
func ProbeVersion(cli string) (bool, string) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()

	// #nosec G204 -- cli is one of a fixed, small set of known backend names.
	cmd := exec.CommandContext(ctx, cli, "--version")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	text := firstLine(stdout.String())
	if text == "" {
		text = firstLine(stderr.String())
	}
	if text == "" {
		text = "(no output)"
	}
	return err == nil, text
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return strings.TrimSpace(line)
}

// authCheck is the cheap, read-only auth signal for one backend. Ports the
// five _probe_*_auth functions, and goes further than Python: opencode
// (`opencode auth list`), claude (`claude auth status`) and codex (`codex
// login status`) each have a status command that reads the local
// credentials, spends no token and calls no model, so their login is
// checked. The others have none, and a skip says so and how to check by
// hand — Python's `ok` ("auth assumed ok") let a newcomer pass doctor and
// fail at the first dispatch. installed lets the caller skip the probe when
// CheckBackends already knows the binary is missing.
func authCheck(name string, installed bool) Check {
	base := "backend." + name + ".auth"
	if !installed {
		return Check{Name: base, Status: StatusSkip, Detail: name + " CLI not installed — auth probe skipped"}
	}
	switch name {
	case "opencode":
		return probeOpencodeAuth()
	case "claude":
		return probeClaudeAuth()
	case "codex":
		return probeCodexAuth()
	}
	how, ok := uncheckedLogin[name]
	if !ok {
		how = "run `" + name + "` once by hand and sign in if it asks."
	}
	return Check{Name: base, Status: StatusSkip,
		Detail:      name + " login not checked: orch has no free, offline way to ask " + name,
		Remediation: how}
}

// uncheckedLogin says, per CLI with no cheap status command, how an operator
// checks the login by hand.
var uncheckedLogin = map[string]string{
	"gemini": "Run `gemini` once by hand and sign in, or set GEMINI_API_KEY.",
	"agy":    "Run `agy` once by hand and sign in with Google if it asks.",
	"muse":   "Run `muse login` (or set META_API_KEY).",
	"pi":     "Run `pi auth check --provider <provider>` for the provider your routes use; `pi auth login <provider>` signs in.",
}

// authStatus runs a CLI's own login status command, bounded by probeTimeout,
// and returns what it printed (stdout and stderr) and whether it exited 0.
// ran is false when the command did not run to an exit (timeout, exec
// failure).
func authStatus(cli string, args ...string) (out string, exit0, ran bool) {
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()
	// #nosec G204 -- cli is one of a fixed, small set of known backend names; args are fixed.
	cmd := exec.CommandContext(ctx, cli, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var buf bytes.Buffer
	cmd.Stdout = &buf
	cmd.Stderr = &buf
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", false, false
	}
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		return "", false, false
	}
	return buf.String(), err == nil, true
}

// notLoggedIn is a status command's "no": an error naming the login command,
// or a warning when an API key in the environment may stand in for it.
func notLoggedIn(name, login string, keys ...string) Check {
	for _, k := range keys {
		if os.Getenv(k) != "" {
			return Check{Name: "backend." + name + ".auth", Status: StatusWarn,
				Detail:      name + " is not logged in; " + k + " is set, which " + name + " may use instead",
				Remediation: "Run `" + login + "` if the first dispatch fails to authenticate."}
		}
	}
	return Check{Name: "backend." + name + ".auth", Status: StatusError,
		Detail:      name + " is not logged in",
		Remediation: "Run `" + login + "` to sign in (or set " + strings.Join(keys, " / ") + ")."}
}

// unreadableStatus is a status command orch could not read: an older CLI
// without it, or output in a shape it does not know. Not a verdict.
func unreadableStatus(name, cmdline, how string) Check {
	return Check{Name: "backend." + name + ".auth", Status: StatusSkip,
		Detail:      name + " login not checked — `" + cmdline + "` gave no answer orch could read",
		Remediation: how}
}

// probeClaudeAuth reads `claude auth status`, JSON by default:
// {"loggedIn": true, "authMethod": "claude.ai", ...}; it exits 1 when not
// logged in. Local: no token is spent.
func probeClaudeAuth() Check {
	const name = "claude"
	how := "Run `claude auth status`; `claude auth login` signs in."
	out, _, ran := authStatus(name, "auth", "status")
	if !ran {
		return unreadableStatus(name, "claude auth status", how)
	}
	var st struct {
		LoggedIn   *bool  `json:"loggedIn"`
		AuthMethod string `json:"authMethod"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &st); err != nil || st.LoggedIn == nil {
		return unreadableStatus(name, "claude auth status", how)
	}
	if !*st.LoggedIn {
		return notLoggedIn(name, "claude auth login", "ANTHROPIC_API_KEY")
	}
	detail := "claude auth status: logged in"
	if st.AuthMethod != "" {
		detail += " (" + st.AuthMethod + ")"
	}
	return Check{Name: "backend.claude.auth", Status: StatusOK, Detail: detail}
}

// probeCodexAuth reads `codex login status`: "Logged in using ChatGPT" (or
// an API key) and exit 0, "Not logged in" and exit 1. Local: it reads
// codex's auth file.
func probeCodexAuth() Check {
	const name = "codex"
	how := "Run `codex login status`; `codex login` signs in."
	out, exit0, ran := authStatus(name, "login", "status")
	text := firstLine(strings.TrimSpace(out))
	switch {
	case !ran:
		return unreadableStatus(name, "codex login status", how)
	case exit0 && strings.HasPrefix(text, "Logged in"):
		return Check{Name: "backend.codex.auth", Status: StatusOK, Detail: "codex login status: " + text}
	case strings.HasPrefix(text, "Not logged in"):
		return notLoggedIn(name, "codex login", "CODEX_API_KEY", "OPENAI_API_KEY")
	default:
		return unreadableStatus(name, "codex login status", how)
	}
}

func probeOpencodeAuth() Check {
	const name = "backend.opencode.auth"
	ctx, cancel := context.WithTimeout(context.Background(), probeTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "opencode", "auth", "list")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	if ctx.Err() != nil {
		return Check{Name: name, Status: StatusWarn, Detail: "opencode auth list timed out (> 5s)"}
	}
	var exitErr *exec.ExitError
	if err != nil {
		if !errors.As(err, &exitErr) {
			return Check{Name: name, Status: StatusWarn, Detail: "opencode auth list failed: " + err.Error()}
		}
		detail := firstLine(stderr.String())
		if detail == "" {
			detail = firstLine(stdout.String())
		}
		if detail == "" {
			detail = "auth list nonzero exit"
		}
		if len(detail) > 200 {
			detail = detail[:200]
		}
		return Check{Name: name, Status: StatusError, Detail: detail, Remediation: "Run `opencode auth login` to authenticate."}
	}
	return Check{Name: name, Status: StatusOK, Detail: "opencode auth list ok"}
}

func isExitError(err error, target **exec.ExitError) bool {
	e, ok := err.(*exec.ExitError)
	if ok {
		*target = e
	}
	return ok
}
