package cli

import (
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// A process on a server takes what the daemon's computers said into account
// whenever its own file would let a report leave, or only lacks the notice.
func TestConnectedComputersAreAsked(t *testing.T) {
	for _, tc := range []struct {
		name   string
		own    int // the notice version in this computer's file
		answer wire.Connected
		want   telemetry.Reason
		asked  bool
	}{
		{"a yes stands for the notice", 0, wire.Connected{On: true}, telemetry.ReasonNone, true},
		{"nobody", 0, wire.Connected{}, telemetry.ReasonNoNotice, true},
		{"a no over the file's own notice", telemetry.NoticeVersion, wire.Connected{Off: true}, telemetry.ReasonConnectedOff, true},
		{"off here needs no asking", -1, wire.Connected{On: true}, telemetry.ReasonOff, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			personHome(t)
			asked := false
			withCollector(t)
			own := telemetryConditions
			telemetryConditions = func(release, off bool, err error) telemetry.Conditions {
				c := own(release, off, err)
				c.Choice.NoticeVersion = max(tc.own, 0)
				if tc.own < 0 {
					no := false
					c.Choice.Enabled = &no
				}
				return c
			}
			previous := connectedComputers
			t.Cleanup(func() { connectedComputers = previous })
			connectedComputers = func(time.Duration) (wire.Connected, error) { asked = true; return tc.answer, nil }

			c, _ := conditionsHere(&projectFlags{}, "v1.0.0")
			if _, why := telemetry.MaySend(c); why != tc.want || asked != tc.asked {
				t.Errorf("reason %q, asked %v; want %q, %v", why, asked, tc.want, tc.asked)
			}
		})
	}
}
