package main

import (
	"log"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
)

// When to download a release (appupdate, D11 of the arch). The rules take the
// eligibility and room answers as values.
type (
	policy   = appupdate.Policy
	decision = appupdate.Decision
)

// recordAttempt notes in state.json what came of downloading the archive with
// digest sha.
func recordAttempt(store *appupdate.Store, sha string, err error, now time.Time) {
	if saveErr := store.Update(func(s *updateState) { appupdate.Record(s, sha, err, now) }); saveErr != nil {
		log.Printf("orch-desktop: update: %v", saveErr)
	}
}
