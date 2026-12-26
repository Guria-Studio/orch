package cli

import (
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
)

// TestDashboardAcceptGetsTheProjectsGuard: the dashboard's Accept guards as
// config.yaml says, not as a zero value or the defaults would.
func TestDashboardAcceptGetsTheProjectsGuard(t *testing.T) {
	want := config.Guard{Secrets: "warn", Debug: "block", Protected: "block", ProtectedPaths: []string{"keys/"}}
	p := &project.Project{Paths: config.Paths{Root: t.TempDir()}, Config: config.Config{Guard: want}}
	if got := projectDashboardOptions(p, nil, nil).Steer.Guard; !reflect.DeepEqual(got, want) {
		t.Errorf("guard = %+v, want %+v", got, want)
	}
}
