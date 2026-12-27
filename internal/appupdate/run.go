package appupdate

import (
	"context"
	"os/exec"
	"time"
)

// maxToolOutput is what is kept of a tool's output; the tools say far less, and
// the new version at its self-check must not fill the helper's memory.
const maxToolOutput = 64 << 10

// capped keeps the first maxToolOutput bytes written to it and takes the rest.
type capped struct{ b []byte }

func (c *capped) Write(p []byte) (int, error) {
	c.b = append(c.b, p[:min(len(p), maxToolOutput-len(c.b))]...)
	return len(p), nil
}

// RunTool is the Runner of the running app: the combined output, bounded.
func RunTool(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- the system's own tools, on paths this app made
	// A child that keeps the pipe does not outlive the deadline.
	cmd.WaitDelay = 5 * time.Second
	out := &capped{}
	cmd.Stdout, cmd.Stderr = out, out
	err := cmd.Run()
	return out.b, err
}
