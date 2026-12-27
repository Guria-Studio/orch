package appupdate

import (
	"context"
	"os"
	"strings"
	"testing"
)

// What a tool, or the new version at its self-check, prints is not held whole.
func TestRunToolKeepsABoundedOutput(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("no shell")
	}
	out, err := RunTool(context.Background(), "/bin/sh", "-c",
		"echo first; i=0; while [ $i -lt 4096 ]; do echo 0123456789012345678901234567890123456789012345678901234567890123; i=$((i+1)); done; echo last >&2")
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != maxToolOutput || !strings.HasPrefix(string(out), "first\n") {
		t.Errorf("kept %d bytes, starting %.20q", len(out), out)
	}
}
