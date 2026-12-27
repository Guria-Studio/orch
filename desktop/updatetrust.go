package main

import (
	"context"

	"github.com/Guria-Studio/orch/internal/appupdate"
)

// The checks a downloaded app must pass before it is kept, and again before it
// is installed (appupdate, docs/arch/008-desktop-auto-update.md D5).

// newVerifier checks a candidate against running, the bundle this process runs
// from.
func newVerifier(run commandRunner, running string) verifier {
	return appupdate.NewVerifier(run, running)
}

// teamID is the team that signed app; an error when none did.
func teamID(ctx context.Context, run commandRunner, app string) (string, error) {
	return appupdate.TeamID(ctx, run, app)
}
