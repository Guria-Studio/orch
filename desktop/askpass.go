package main

import (
	"io"
	"os"
	"os/exec"
)

// The app is also ssh's askpass helper (arch 002, C7 *Prompts*, D8): the
// ssh dialer runs ssh with SSH_ASKPASS set to this executable,
// SSH_ASKPASS_REQUIRE=force and ORCH_ASKPASS=1 (sshx.AskpassEnv), so a
// passphrase, password or 2FA prompt runs the app again with the prompt as
// its argument. That run must answer on stdout and exit before anything
// else starts: no window, no tray, no settings read. The answer goes from a
// system dialog to ssh's pipe; it never enters the app's own process, the
// page or a log, and nothing is written under ~/.ssh.

// osascriptPath is the system's AppleScript runner, always present on
// macOS. Elsewhere it is missing, the run fails and ssh sees a refusal.
const osascriptPath = "/usr/bin/osascript"

// askpassScript is the dialog, one line per -e. The prompt is never part of
// it: it reaches the script as item 1 of argv, so nothing ssh (or a server
// that shapes the prompt text) puts in it can become AppleScript. Cancel
// raises error -128, which makes osascript exit 1; OK returns the text,
// which osascript prints with a newline that ssh strips.
var askpassScript = []string{
	`on run argv`,
	`set r to display dialog (item 1 of argv) default answer "" with hidden answer with title "orch"`,
	`return text returned of r`,
	`end run`,
}

// osascriptRunner runs osascript with argv, its stdout going to stdout, and
// returns 0 when it succeeded and 1 otherwise. It is the seam
// tests replace with a fake osascript.
type osascriptRunner func(argv []string, stdout io.Writer) int

// execOsascript runs the osascript at path. Its stdout is the writer given:
// when that is the askpass process's own stdout (an *os.File, ssh's pipe)
// the child writes the answer straight to the descriptor, so the answer
// never passes through this process's memory. Its stderr (osascript's
// "User canceled" message) is dropped and its stdin is empty.
func execOsascript(path string) osascriptRunner {
	return func(argv []string, stdout io.Writer) int {
		cmd := exec.Command(path, argv...)
		cmd.Stdout = stdout
		cmd.Stderr = io.Discard
		if err := cmd.Run(); err != nil {
			// Cancel (exit 1), a signal, or no osascript at all.
			return 1
		}
		return 0
	}
}

// osascriptArgv is the command line for prompt: the script lines as -e
// options, then the prompt as the script's only argument.
func osascriptArgv(prompt string) []string {
	argv := make([]string, 0, 2*len(askpassScript)+1)
	for _, line := range askpassScript {
		argv = append(argv, "-e", line)
	}
	return append(argv, prompt)
}

// runAskpassIfRequested is the first thing main does: as ssh's askpass
// helper it exits with the helper's status; otherwise it returns and the
// app starts.
func runAskpassIfRequested() {
	if code, ok := askpass(os.Getenv, os.Args[1:], os.Stdout, execOsascript(osascriptPath)); ok {
		os.Exit(code)
	}
}

// askpass is the hook's body, with its environment, arguments, stdout and
// osascript given: ok is false unless ORCH_ASKPASS is exactly "1". Then it
// shows the dialog with args[0] as the prompt (empty when ssh gave none),
// the answer going to stdout, and code is 0 on OK and 1 on cancel or when
// the dialog could not be shown, which ssh reports as a refused login.
func askpass(getenv func(string) string, args []string, stdout io.Writer, run osascriptRunner) (code int, ok bool) {
	if getenv("ORCH_ASKPASS") != "1" {
		return 0, false
	}
	prompt := ""
	if len(args) > 0 {
		prompt = args[0]
	}
	if run(osascriptArgv(prompt), stdout) != 0 {
		return 1, true
	}
	return 0, true
}
