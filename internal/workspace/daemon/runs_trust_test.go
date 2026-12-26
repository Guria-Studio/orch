package daemon

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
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

// A daemon from before the question would ignore `trusted` and start the run.
// It is never asked: across builds only the frozen control set is served, in
// both directions, so run.start is refused before anything runs.
func TestRunStartIsRefusedAcrossBuilds(t *testing.T) {
	got := make(chan string, 1)
	f := startDaemon(t, withBuild("build-old"), func(d *Daemon) {
		d.host = trustHost{Host: d.host, orch: trustOrch{Orch: d.host.Orch(), got: got}}
	})
	other := dialBuild(t, f.sock, "build-new")
	if err := other.Call(ctxT(t), wire.MethodRunStart, runParams{Root: t.TempDir(), Trusted: "3b1f"}, nil); !isCode(err, "remote.version_mismatch") {
		t.Errorf("run.start from a client of another build = %v, want remote.version_mismatch", err)
	}
	if len(got) != 0 {
		t.Error("run.start reached the server's host")
	}
}
