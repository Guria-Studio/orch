package sshx

import (
	"strings"
	"testing"
)

// The askpass environment sets exactly SSH_ASKPASS to the executable given,
// SSH_ASKPASS_REQUIRE=force and ORCH_ASKPASS=1, and nothing else.
func TestAskpassEnv(t *testing.T) {
	const exe = "/Applications/Orch.app/Contents/MacOS/orch-desktop"
	got := AskpassEnv(exe)
	want := map[string]string{
		"SSH_ASKPASS":         exe,
		"SSH_ASKPASS_REQUIRE": "force",
		"ORCH_ASKPASS":        "1",
	}
	if len(got) != len(want) {
		t.Fatalf("AskpassEnv = %q, want exactly %d variables", got, len(want))
	}
	seen := map[string]bool{}
	for _, kv := range got {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			t.Fatalf("%q is not KEY=VALUE", kv)
		}
		if seen[k] {
			t.Errorf("%s is set twice", k)
		}
		seen[k] = true
		w, known := want[k]
		if !known {
			t.Errorf("unexpected variable %q", kv)
			continue
		}
		if v != w {
			t.Errorf("%s = %q, want %q", k, v, w)
		}
	}
}

// A path with spaces is kept whole: ssh execs SSH_ASKPASS as one path.
func TestAskpassEnvKeepsThePathWhole(t *testing.T) {
	const exe = "/Users/me/My Apps/orch desktop"
	if got := AskpassEnv(exe)[0]; got != "SSH_ASKPASS="+exe {
		t.Errorf("SSH_ASKPASS entry = %q", got)
	}
}
