package main

import (
	"context"
	"testing"

	"github.com/Guria-Studio/orch/internal/update"
)

// The codes and the probes are tested in internal/appupdate; here, that the
// facts of a test binary, which is in no bundle, run no tool.
func TestLocationFacts(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	run := func(context.Context, string, ...string) ([]byte, error) {
		t.Error("a tool ran")
		return nil, nil
	}
	for want, f := range map[string]struct {
		current       string
		dev, checkOff bool
	}{
		"not-bundle":  {current: "v0.30.0"},
		"dev":         {current: "v0.30.0", dev: true},
		"off-setting": {current: "v0.30.0", checkOff: true},
	} {
		if got := eligibility(locationFacts(context.Background(), run, f.current, f.dev, f.checkOff)); got != want {
			t.Errorf("eligibility = %q, want %q", got, want)
		}
	}
	t.Setenv(update.DisableEnv, "1")
	if got := eligibility(locationFacts(context.Background(), run, "v0.30.0", false, false)); got != "off-env" {
		t.Errorf("eligibility = %q, want off-env", got)
	}
}
