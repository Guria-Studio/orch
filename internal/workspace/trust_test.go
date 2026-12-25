package workspace

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"
)

func TestTrustedRun(t *testing.T) {
	ctx := context.Background()
	if got := TrustedRun(ctx); got != "" {
		t.Errorf("TrustedRun of a plain context = %q, want empty", got)
	}
	if got := TrustedRun(WithTrustedRun(ctx, "")); got != "" {
		t.Errorf("TrustedRun after an empty hash = %q, want empty", got)
	}
	if got := TrustedRun(WithTrustedRun(ctx, "abc")); got != "abc" {
		t.Errorf("TrustedRun = %q, want abc", got)
	}
}

func TestRunCommandsHash(t *testing.T) {
	base := []RunCommand{{Key: "a", Command: "make x"}, {Key: "b", Command: "make y"}}
	if got := RunCommandsHash(nil); got != "" {
		t.Errorf("hash of no commands = %q, want empty", got)
	}
	if got := RunCommandsHash([]RunCommand{}); got != "" {
		t.Errorf("hash of an empty list = %q, want empty", got)
	}
	h := RunCommandsHash(base)
	if !regexp.MustCompile(`^[0-9a-f]{64}$`).MatchString(h) {
		t.Fatalf("hash = %q, want hex sha256", h)
	}
	// The hex sha256 of the JSON of the ordered list.
	const want = `[{"key":"a","command":"make x"},{"key":"b","command":"make y"}]`
	sum := sha256.Sum256([]byte(want))
	if got := hex.EncodeToString(sum[:]); got != h {
		t.Errorf("hash = %q, want that of %s", h, want)
	}
	changed := map[string][]RunCommand{
		"a character": {{Key: "a", Command: "make z"}, {Key: "b", Command: "make y"}},
		"the order":   {base[1], base[0]},
		"a key":       {{Key: "c", Command: "make x"}, {Key: "b", Command: "make y"}},
	}
	for name, list := range changed {
		if RunCommandsHash(list) == h {
			t.Errorf("changing %s keeps the hash", name)
		}
	}
}
