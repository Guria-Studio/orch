package main

import (
	"bytes"
	"testing"
)

// Without ORCH_ASKPASS=1 the hook lets the app start; with it the app is
// ssh's askpass helper, and until F5.5.T3 shows the dialog it answers
// nothing and exits 1, which ssh reports as a refused login.
func TestAskpassHook(t *testing.T) {
	for _, v := range []string{"", "0", "true", " 1"} {
		var out bytes.Buffer
		env := func(k string) string {
			if k == "ORCH_ASKPASS" {
				return v
			}
			return ""
		}
		if code, ok := askpass(env, []string{"Enter passphrase for key '/x': "}, &out); ok {
			t.Errorf("ORCH_ASKPASS=%q: the hook took over (exit %d), want the app to start", v, code)
		}
	}

	var out bytes.Buffer
	env := func(k string) string {
		if k == "ORCH_ASKPASS" {
			return "1"
		}
		return ""
	}
	code, ok := askpass(env, []string{"Enter passphrase for key '/x': "}, &out)
	if !ok || code != 1 {
		t.Errorf("ORCH_ASKPASS=1: askpass = %d, %v; want exit 1", code, ok)
	}
	if out.Len() != 0 {
		t.Errorf("the stub answered %q, want nothing on stdout", out.String())
	}
}
