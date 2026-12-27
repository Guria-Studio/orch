package main

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/appupdate"
)

// The checks are tested in internal/appupdate; here, that the app's verifier
// is that one and refuses when no tool answers.
func TestTrustWiring(t *testing.T) {
	var ran []string
	none := func(_ context.Context, name string, _ ...string) ([]byte, error) {
		ran = append(ran, name)
		return []byte("TeamIdentifier=not set\n"), nil
	}
	err := newVerifier(none, "/running/orch.app")(context.Background(), t.TempDir(), "v0.31.0", "v0.30.0")
	if appupdate.Reason(err) != "team" || len(ran) != 1 {
		t.Errorf("%v after %v", err, ran)
	}
	if team, err := teamID(context.Background(), none, "/x"); err == nil {
		t.Errorf("teamID = %q", team)
	}
}
