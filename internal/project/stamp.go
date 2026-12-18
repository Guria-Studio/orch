package project

import (
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// Stamp is t as the database writes a timestamp (state.FormatTS): one UTC
// spelling, for a front end that stamps what it read (orch_show's "as of")
// without importing internal/state.
func Stamp(t time.Time) string { return state.FormatTS(t) }
