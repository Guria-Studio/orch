package appupdate

import (
	"strings"
	"testing"
)

// The flag is a contract between versions: an installed app runs a newer one
// with it (docs/RELEASING.md). It never changes, and whatever receives it
// prints its version and does nothing else.
func TestSelfCheckContract(t *testing.T) {
	if SelfCheckArg != "--self-check" {
		t.Errorf("SelfCheckArg = %q: installed apps send --self-check", SelfCheckArg)
	}
	for _, args := range [][]string{{"--self-check"}, {"--orch-reopened", "--self-check"}, {"--self-check", "more"}} {
		var out strings.Builder
		if !AnswerSelfCheck(args, "v0.31.0", &out) || out.String() != "v0.31.0\n" {
			t.Errorf("%q: printed %q", args, out.String())
		}
	}
	for _, args := range [][]string{nil, {"--orch-reopened"}, {"--self-check=1"}} {
		var out strings.Builder
		if AnswerSelfCheck(args, "v0.31.0", &out) || out.String() != "" {
			t.Errorf("%q: answered %q", args, out.String())
		}
	}
}
