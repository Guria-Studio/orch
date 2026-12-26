package dashboard

import (
	"net/http"
	"strconv"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/preflight"
	"github.com/Guria-Studio/orch/internal/router"
)

// /api/preflight is what would stop the next run (F31.2.T1). Operator only —
// it is not on the stakeholder allow-list.

func (s *Server) preflightRoutes() []route {
	return []route{{pattern: "GET /api/preflight", name: "api_preflight", handler: s.handlePreflight}}
}

func (s *Server) handlePreflight(w http.ResponseWriter, r *http.Request) {
	if s.state == nil {
		s.failRead(w, "preflight", errNoBackend)
		return
	}
	ctx := r.Context()
	view, err := s.loadView(ctx)
	if err != nil {
		s.failRead(w, "preflight", err)
		return
	}
	events, err := s.state.AllEvents(ctx, 0)
	if err != nil {
		s.failRead(w, "preflight", err)
		return
	}
	// The same fallbacks `orch run` takes.
	cfg := config.Defaults()
	if loaded, lErr := config.Load(s.paths.ConfigYAML, s.paths.Root); lErr == nil {
		cfg = loaded.Config
	}
	rtr, rErr := router.Load(s.paths.RouterYAML())
	if rErr != nil {
		rtr = router.Router{}
	}
	onlySmall, _ := strconv.ParseBool(r.URL.Query().Get("only_small"))
	writeJSON(w, http.StatusOK, preflight.Check(ctx, preflight.Source{
		Tasks: view.Tasks, Events: events, Root: s.paths.Root, Routes: rtr, Config: cfg,
		OnlySmall: onlySmall, WorktreeMode: cfg.Dispatch.WorktreeMode,
	}))
}
