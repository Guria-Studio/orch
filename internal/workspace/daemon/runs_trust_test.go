package daemon

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// trustOrch records the trusted hash of the context RunStart gets.
type trustOrch struct {
	workspace.Orch
	got chan string
}

func (o trustOrch) RunStart(ctx context.Context, _ string) (workspace.RunState, error) {
	o.got <- workspace.TrustedRun(ctx)
	return workspace.RunState{}, nil
}

type trustHost struct {
	workspace.Host
	orch workspace.Orch
}

func (h trustHost) Orch() workspace.Orch { return h.orch }

// The hash the person allowed travels with run.start into the server's
// context (F27.3); a start without one carries none.
func TestRunStartCarriesTheTrustedHash(t *testing.T) {
	got := make(chan string, 2)
	f := startDaemon(t, func(d *Daemon) {
		d.host = trustHost{Host: d.host, orch: trustOrch{Orch: d.host.Orch(), got: got}}
	})
	rc, _ := client(t, f)

	for _, hash := range []string{"3b1f", ""} {
		if _, err := rc.Orch().RunStart(workspace.WithTrustedRun(ctxT(t), hash), t.TempDir()); err != nil {
			t.Fatal(err)
		}
		if seen := wait(t, got, "run.start on the server"); seen != hash {
			t.Errorf("the server's context holds %q, want %q", seen, hash)
		}
	}
}
