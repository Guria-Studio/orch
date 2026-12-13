package main

import (
	"io"
	"os"
)

// The app is also ssh's askpass helper (arch 002, C7 *Prompts*, D8): the
// ssh dialer runs ssh with SSH_ASKPASS set to this executable,
// SSH_ASKPASS_REQUIRE=force and ORCH_ASKPASS=1, so a passphrase, password
// or 2FA prompt runs the app again with the prompt as its argument. That
// run must answer on stdout and exit before anything else starts: no
// window, no tray, no settings read. The answer goes from a system dialog
// to ssh's pipe; it never enters the app's own process, the page or a log,
// and nothing is written under ~/.ssh.

// runAskpassIfRequested is the first thing main does: as ssh's askpass
// helper it exits with the helper's status; otherwise it returns and the
// app starts.
func runAskpassIfRequested() {
	if code, ok := askpass(os.Getenv, os.Args[1:], os.Stdout); ok {
		os.Exit(code)
	}
}

// askpass is the hook's body, with its environment, arguments and stdout
// given: ok is false unless ORCH_ASKPASS is exactly "1". This skeleton
// answers nothing and exits 1, which ssh reports as a refused login;
// F5.5.T3 shows the osascript dialog with args[0] as the prompt and prints
// its answer to stdout.
func askpass(getenv func(string) string, args []string, stdout io.Writer) (code int, ok bool) {
	if getenv("ORCH_ASKPASS") != "1" {
		return 0, false
	}
	_, _ = args, stdout // F5.5.T3: the prompt and where its answer goes
	return 1, true
}
