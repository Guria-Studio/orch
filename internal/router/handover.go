package router

import (
	"maps"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
)

// DefaultHandover are the routes a small task is handed over to when none is
// written: r's claude sonnet ones, then its codex ones, each by key, and none
// on a server of its own. The engine picks from them, and a recipe adds a
// planner route only when there is none.
func DefaultHandover(r Router) []string {
	var sonnet, codex []string
	for _, key := range slices.Sorted(maps.Keys(r)) {
		switch route := r[key]; {
		case providers.ServerURL(route, providers.PiAgentDir()) != "":
		case route.Backend == model.BackendClaude && strings.Contains(route.CLIModel, "sonnet"):
			sonnet = append(sonnet, key)
		case route.Backend == model.BackendCodex:
			codex = append(codex, key)
		}
	}
	return append(sonnet, codex...)
}
