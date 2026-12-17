package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/show"
)

// orch_show's bridge comes only from the two variables, and only when the
// socket answers; anything else leaves it nil and says why on stderr.
func TestShowFromEnv(t *testing.T) {
	b, err := show.Listen("")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

	var stderr bytes.Buffer
	if c := showFromEnv(env(nil), &stderr); c != nil || stderr.Len() != 0 {
		t.Errorf("no variables: client %v, stderr %q; want nil and silence", c, stderr.String())
	}
	if c := showFromEnv(env(map[string]string{"ORCH_SHOW_SOCKET": b.Socket(), "ORCH_SHOW_TOKEN": b.Token()}), &stderr); c == nil {
		t.Errorf("a live bridge gave no client; stderr %q", stderr.String())
	}
	stderr.Reset()
	if c := showFromEnv(env(map[string]string{"ORCH_SHOW_SOCKET": b.Socket() + "-gone", "ORCH_SHOW_TOKEN": "x"}), &stderr); c != nil || !strings.Contains(stderr.String(), "orch_show") {
		t.Errorf("a dead socket: client %v, stderr %q; want nil and a note", c, stderr.String())
	}
}
