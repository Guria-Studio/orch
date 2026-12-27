package dashboard

import (
	"fmt"
	"net/http"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
)

// The routes this phase wires. G5.2(b) adds the read endpoints; tunnel is
// G5.6.
//
// The names are Python's route names, verbatim, because the stakeholder
// allow-list matches on them — `DEFAULT_STAKEHOLDER_ROUTES` lists
// `api_whoami`, not `/api/whoami`. A renamed route here silently changes who
// can reach it, which is why they are written next to the pattern rather than
// derived from it.
func (s *Server) routes() []route {
	out := []route{
		{pattern: "GET /api/whoami", name: "api_whoami", handler: s.handleWhoami},
		{pattern: "GET /api/config/status", name: "api_config_status", handler: s.handleConfigStatus},
	}
	out = append(out, s.readRoutes()...)
	out = append(out, s.metricRoutes()...)
	out = append(out, s.usageRoutes()...)
	out = append(out, s.ciRoutes()...)
	out = append(out, s.testsRoutes()...)
	out = append(out, s.sprintRoutes()...)
	out = append(out, s.nowRoutes()...)
	out = append(out, s.activityRoutes()...)
	out = append(out, s.receiptRoutes()...)
	out = append(out, s.estimateRoutes()...)
	out = append(out, s.preflightRoutes()...)
	out = append(out, s.integrationRoutes()...)
	out = append(out, s.routerSuggestRoutes()...)
	out = append(out, s.releasesRoutes()...)
	out = append(out, s.stakeholderRoutes()...)
	out = append(out, s.portalRoutes()...)
	out = append(out, s.tunnelRoutes()...)
	out = append(out, s.budgetRoutes()...)
	out = append(out, s.toolsRoutes()...)
	out = append(out, s.quotaRoutes()...)
	out = append(out, s.providerRoutes()...)
	out = append(out, s.skillsRoutes()...)
	out = append(out, s.settingsRoutes()...)
	out = append(out, s.steerRoutes()...)
	out = append(out, s.claudePermissionRoutes()...)
	out = append(out, s.taskEditRoutes()...)
	out = append(out, s.knowledgeRoutes()...)
	out = append(out, s.reviewRoutes()...)
	out = append(out, s.findingsRoutes()...)
	out = append(out, s.judgeRoutes()...)
	out = append(out, s.flowRoutes()...)
	out = append(out, s.packageRoutes()...)
	out = append(out, s.openModelRoutes()...)
	return append(out, s.streamRoutes()...)
}

// whoamiPayload is `/api/whoami`'s body.
//
// What the page needs to know which pages to show, and deliberately not more.
// Python's comment is explicit that this is NOT part of `/api/config`: that
// endpoint is operator-only and its payload carries budgets, the findings repo
// and the state backend, none of which a stakeholder session should see. The
// profile itself is not a secret — the token is — so the SPA reads it to hide
// operator-only navigation.
type whoamiPayload struct {
	Profile string `json:"profile"`
	// Routes is the stakeholder allow-list, by route name, and only for the
	// stakeholder profile: the SPA shows exactly the pages whose data route
	// is on it. Omitted for operator and both, whose SPA surface is ungated.
	Routes []string `json:"routes,omitempty"`
	// Portfolio is true at the root of `orch dashboard --portfolio` only
	// (Portfolio.handleWhoami): there the SPA has a list of projects to show
	// and no project of its own to ask about.
	Portfolio bool `json:"portfolio,omitempty"`
}

// portalViewKey marks a request the tunnel let in on a portal-level token:
// the client's view of an operator dashboard (tunnelroutes.go).
type portalViewKey struct{}

// handleWhoami answers a portal-link request as the stakeholder it is, so the
// SPA it opens shows the client only their pages — the server refuses the
// rest anyway, but a menu of 403s is not a view.
func (s *Server) handleWhoami(w http.ResponseWriter, r *http.Request) {
	payload := whoamiPayload{Profile: string(s.cfg.Profile)}
	if s.cfg.Profile == ProfileStakeholder || r.Context().Value(portalViewKey{}) != nil {
		payload.Profile = string(ProfileStakeholder)
		payload.Routes = s.cfg.StakeholderRoutes
	}
	writeJSON(w, http.StatusOK, payload)
}

// configStatusPayload is `/api/config/status`'s body.
//
// It answers one question — is this project set up — and the other fields say
// WHICH part is missing rather than only that something is. The SPA's setup
// wizard that asked it is gone (#549): a project with nothing set up gets the
// welcome page now, and one half set up gets the Now page's first-run
// checklist (/api/onboarding), which says what to fix. The route stays as a
// stable read for scripts, and it is the gate tests' plain data route.
type configStatusPayload struct {
	IsSetup      bool   `json:"is_setup"`
	ProjectID    string `json:"project_id"`
	SpecRoot     string `json:"spec_root"`
	Backend      string `json:"backend"`
	BudgetPreset string `json:"budget_preset"`
	// Error carries a load failure as text, matching Python, which returns
	// `{"is_setup": false, "error": ...}` with a 200 rather than a 5xx. The
	// SPA renders the wizard either way, and a project too broken to read is
	// the strongest possible case for showing it.
	Error string `json:"error,omitempty"`
}

func (s *Server) handleConfigStatus(w http.ResponseWriter, _ *http.Request) {
	payload, err := s.configStatus()
	if err != nil {
		writeJSON(w, http.StatusOK, configStatusPayload{Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, payload)
}

// configStatus reads the four things that make a project "set up".
//
// All four, and the AND is the point: a project with a config but no
// `tasks.json` meta, or with a spec root and no backend, is half-scaffolded
// and the wizard is the right answer. Python checks the same four.
func (s *Server) configStatus() (configStatusPayload, error) {
	var out configStatusPayload

	loaded, err := config.Load(s.paths.ConfigYAML, s.paths.Root)
	if err != nil {
		return out, fmt.Errorf("reading %s: %w", s.paths.ConfigYAML, err)
	}
	out.SpecRoot = loaded.Config.SpecRoot
	out.Backend = loaded.Config.State.Backend
	out.BudgetPreset = loaded.Config.BudgetsPreset

	tf, err := project.Definitions(s.paths.TasksJSON())
	if err != nil {
		return out, err // names the file and whether reading or parsing failed
	}
	out.ProjectID = tf.Meta.Project

	out.IsSetup = out.ProjectID != "" && out.SpecRoot != "" &&
		out.Backend != "" && out.BudgetPreset != ""
	return out, nil
}
