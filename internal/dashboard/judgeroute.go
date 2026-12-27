package dashboard

import (
	"net/http"

	"github.com/Guria-Studio/orch/internal/project"
)

// The optional judge (ARCH 009): an operator route, the stakeholder allow-list
// does not name it.
func (s *Server) judgeRoutes() []route {
	return []route{{pattern: "GET /api/judge", name: "api_judge", handler: s.handleJudge}}
}

func (s *Server) handleJudge(w http.ResponseWriter, r *http.Request) {
	if s.state == nil {
		s.failRead(w, "judge", errNoBackend)
		return
	}
	report, err := project.ReadJudge(r.Context(), s.state, s.paths)
	if err != nil {
		s.failRead(w, "judge", err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}
