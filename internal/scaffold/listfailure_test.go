package scaffold

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

// Why a CLI gave no list is what --model says: "not installed" sends a person
// with a loaded machine to the wrong place.
func TestModelChoiceSaysWhyThereIsNoList(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	for name, c := range map[string]struct {
		script, want string
		limit        time.Duration
	}{
		"too slow": {`exec /bin/sleep 120`, "opencode took longer than 1 s to list its models", time.Second},
		"fails":    {`echo 'database is locked' >&2; exit 1`, "`opencode models` failed: exit status 1: database is locked", time.Minute},
		"no model": {`echo 'log in first'`, "`opencode models` listed no model orch can read", time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCLIs(t, map[string]string{"opencode": c.script})
			prev := patientTimeout
			patientTimeout = func(model.Backend) time.Duration { return c.limit }
			t.Cleanup(func() { patientTimeout = prev })

			lists, why := DiscoverModelsPatiently(context.Background(), router.OnPath)
			_, err := ParseModelChoices([]string{"opencode=a/b"}, lists, why)
			if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "not installed") {
				t.Errorf("err = %v, want %q", err, c.want)
			}
		})
	}
	t.Run("not installed", func(t *testing.T) {
		fakeCLIs(t, nil)
		lists, why := DiscoverModelsPatiently(context.Background(), router.OnPath)
		_, err := ParseModelChoices([]string{"opencode=a/b"}, lists, why)
		if err == nil || !strings.Contains(err.Error(), "opencode is not installed (not on PATH)") {
			t.Errorf("err = %v", err)
		}
	})
}

// A command nobody waits on in a screen gives a loaded machine its time.
func TestThePatientListOutlastsTheQuickOne(t *testing.T) {
	if quick, patient := discoverTimeout(model.BackendOpencode), patientTimeout(model.BackendOpencode); quick != 5*time.Second || patient < 30*time.Second {
		t.Errorf("limits = %v and %v", quick, patient)
	}
}
