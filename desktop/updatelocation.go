package main

import (
	"context"
	"os"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/update"
)

// Whether this app can replace itself (appupdate, C7 of the arch).

// eligibility is why it cannot, "" when it can.
func eligibility(in appupdate.Facts) string { return appupdate.Eligibility(in) }

// locationFacts gathers the facts about this process. checkOff is the setting
// Update check turned off. The team is asked for, with a tool, only when
// nothing else already rules the update out.
func locationFacts(ctx context.Context, run commandRunner, current string, dev, checkOff bool) appupdate.Facts {
	f := appupdate.Facts{
		OffEnv:     os.Getenv(update.DisableEnv) != "",
		OffSetting: checkOff,
		Dev:        dev || !update.IsRelease(current),
	}
	exe, err := os.Executable()
	if err != nil {
		return f // no bundle
	}
	f = f.Look(exe)
	if appupdate.Eligibility(f) == "" {
		_, err := teamID(ctx, run, f.Bundle)
		f.Unsigned = err != nil
	}
	return f
}
