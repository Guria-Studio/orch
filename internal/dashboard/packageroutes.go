package dashboard

import (
	"net/http"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
)

// What each package delivered (F30), the IDE's delivery view. An operator
// read: api_packages is on no stakeholder allow-list unless the operator
// adds it.

func (s *Server) packageRoutes() []route {
	return []route{{pattern: "GET /api/packages", name: "api_packages", handler: s.handlePackages}}
}

func (s *Server) handlePackages(w http.ResponseWriter, r *http.Request) {
	out, err := s.packages(r)
	if err != nil {
		s.failRead(w, "packages", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) packages(r *http.Request) ([]project.Package, error) {
	v, err := s.loadTasks(r.Context())
	if err != nil {
		return nil, err
	}
	events, err := s.state.AllEvents(r.Context(), 0)
	if err != nil {
		return nil, err
	}
	spend, err := s.state.AllSpend(r.Context(), time.Time{})
	if err != nil {
		return nil, err
	}
	specRoot := config.Defaults().SpecRoot
	if loaded, err := config.Load(s.paths.ConfigYAML, s.paths.Root); err == nil {
		specRoot = loaded.Config.SpecRoot
	}
	outline, err := project.SpecOutline(s.paths.Root, specRoot, v.Tasks)
	if err != nil {
		// The specs only give titles here: show the view without them.
		s.log.Warn("packages: a spec could not be read; its titles are left out", "err", err)
	}
	return project.Packages(v.Tasks, events, spend, s.pricing(), outline), nil
}
