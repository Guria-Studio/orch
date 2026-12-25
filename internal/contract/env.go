package contract

import (
	"fmt"
	"log/slog"
)

// Env is a process's environment, as `NAME=value` strings. It holds every
// secret of the machine the run is on, so printing it, with any verb or
// through slog, says only how many variables it has. A []string assigns to and
// from it.
//
// fmt cannot reach this from an unexported field of an outer struct, and
// encoding/json writes the values: print neither a whole Scheduler nor an
// exec.Cmd, and do not encode a Dispatch.
type Env []string

// Format implements fmt.Formatter, which every verb but %T and %p goes
// through.
func (e Env) Format(f fmt.State, _ rune) {
	_, _ = fmt.Fprintf(f, "Env(%d variables)", len(e))
}

// LogValue implements slog.LogValuer: the JSON handler would encode the
// values otherwise.
func (e Env) LogValue() slog.Value { return slog.StringValue(fmt.Sprint(e)) }
