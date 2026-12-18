package sshx

// AskpassEnv is what the ssh dialer adds to ssh's environment so that a
// passphrase, password or 2FA prompt reaches the person as a system dialog
// (docs/arch/002-remote-workspace.md, C7 *Prompts*, D8): ssh runs exe, the
// app's own executable, as its askpass helper with the prompt as its only
// argument; SSH_ASKPASS_REQUIRE=force makes it do so without a DISPLAY and
// even when ssh has a terminal (OpenSSH 8.4 and later); ORCH_ASKPASS=1 tells
// the app it was started as that helper, so it shows the dialog, prints the
// answer to ssh's pipe and exits before anything else starts.
//
// The result is appended to the dialer's environment (os.Environ() plus
// these); a later entry wins, so an inherited SSH_ASKPASS is overridden.
// Nothing here carries a secret: the answer only ever travels from the
// dialog to ssh's pipe.
func AskpassEnv(exe string) []string {
	return []string{
		"SSH_ASKPASS=" + exe,
		"SSH_ASKPASS_REQUIRE=force",
		"ORCH_ASKPASS=1",
	}
}
