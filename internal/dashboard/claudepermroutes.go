package dashboard

import (
	"net/http"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
)

// The claude permissions a project is missing and what each task was refused,
// and "allow and try again". Neither grants: a person grants in the desktop
// app's window or with `orch claude-permissions`, never over HTTP, which an
// agent with a network tool could call. The GET is also how a client learns
// this orch passes grants on: an older one answers 404.

// claudePermissionsPayload is GET /api/claude-permissions.
type claudePermissionsPayload struct {
	Version int `json:"version"`
	// UsesClaude is false when no task routes to claude: nothing to propose.
	UsesClaude bool `json:"uses_claude"`
	// Problem is why nothing can be granted here, when something stops it.
	Problem *settingsProblem         `json:"problem,omitempty"`
	Groups  []doctor.PermissionGroup `json:"groups"`
	Tasks   []refusedNotice          `json:"tasks"`
	// Unapproved are the items of the project's settings no dispatch gets
	// until the person approves them; Approved those the person did.
	Unapproved []doctor.UnapprovedRule `json:"unapproved"`
	Approved   []doctor.ApprovedItem   `json:"approved"`
	// Undenied are the rules taken back that no deny holds.
	Undenied []doctor.UndeniedRule `json:"undenied"`
	// SettingsTracked says git tracks .claude/settings.json, so a change to it
	// shows in the project's diff.
	SettingsTracked bool `json:"settings_tracked"`
	// ACP are the ACP agents the tasks use (internal/acpgate). Nothing
	// approves one over HTTP.
	ACP []acpgate.Agent `json:"acp"`
}

type settingsProblem struct {
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// refusedNotice is what one task's latest attempt was refused.
type refusedNotice struct {
	TaskID  string `json:"task_id"`
	Title   string `json:"title"`
	Status  string `json:"status"`
	Backend string `json:"backend"`
	At      string `json:"at"`
	// Grantable is false for a backend whose permissions orch does not grant
	// here (agy's settings are the user's, for every project).
	Grantable bool                    `json:"grantable"`
	Rules     []doctor.PermissionRule `json:"rules"`
	// Calls are the raw refused calls; Unfixable those no rule unblocks.
	Calls     []string `json:"calls"`
	Unfixable []string `json:"unfixable"`
}

func (s *Server) claudePermissionRoutes() []route {
	return []route{
		{pattern: "GET /api/claude-permissions", name: "api_claude_permissions", handler: s.handleClaudePermissions},
		{pattern: "POST /api/task/{id}/retry-allowed", name: "api_task_retry_allowed", handler: s.handleRetryAllowed},
	}
}

func (s *Server) handleClaudePermissions(w http.ResponseWriter, r *http.Request) {
	// The refused calls are command lines of this machine.
	switch {
	case s.cfg.Profile != ProfileOperator || s.clientView(r):
		writeJSON(w, http.StatusForbidden, errorPayload{Detail: "operator only"})
		return
	case !isLocalRequest(r) || !sameOriginLocal(r):
		writeJSON(w, http.StatusForbidden, errorPayload{Detail: "loopback only"})
		return
	}
	view, err := s.loadTasks(r.Context())
	if err != nil {
		s.failRead(w, "claude permissions", err)
		return
	}
	events, err := s.state.AllEvents(r.Context(), 0)
	if err != nil {
		s.failRead(w, "claude permissions", err)
		return
	}
	// A config that does not load leaves the detected checks.
	cfg, _ := config.Load(s.paths.ConfigYAML, s.paths.Root)
	root := s.paths.Root

	denied := project.ClaudeDenials(events)
	out := claudePermissionsPayload{Version: 1, UsesClaude: len(denied) > 0 || s.usesClaude(view.Tasks),
		Groups: []doctor.PermissionGroup{}, Tasks: []refusedNotice{},
		Unapproved: []doctor.UnapprovedRule{}, Approved: []doctor.ApprovedItem{}, Undenied: []doctor.UndeniedRule{}, SettingsTracked: doctor.ClaudeSettingsTracked(root)}
	if code, reason := doctor.ClaudeSettingsProblem(root); code != "" {
		out.Problem = &settingsProblem{Code: code, Reason: reason}
	}
	if out.UsesClaude {
		out.Groups = append(out.Groups, doctor.Proposal(root, cfg.Config, denied)...)
		out.Unapproved = append(out.Unapproved, doctor.Unapproved(root, cfg.Config, denied...)...)
		out.Approved = append(out.Approved, doctor.Approved(root, cfg.Config)...)
		out.Undenied = doctor.Undenied(root)
	}
	// A router that does not load names no acp route.
	rtr, _ := router.Load(s.paths.RouterYAML())
	out.ACP = acpgate.Agents(r.Context(), root, s.paths.ConfigYAML, acpgate.Uses(view.Tasks, rtr, cfg.Config.Supervision.HandoverTo))
	latest := project.LatestDenials(events)
	for _, t := range view.Tasks {
		e, ok := latest[t.ID]
		if !ok || t.Status == model.StatusDone {
			continue
		}
		n := refusedNotice{TaskID: t.ID, Title: t.Title, Status: string(t.Status), Backend: e.Backend, At: e.TS,
			Grantable: e.Backend == "" || e.Backend == "claude",
			Rules:     []doctor.PermissionRule{}, Calls: project.RefusedCalls(e), Unfixable: []string{}}
		if n.Grantable {
			rules, rest := doctor.DeniedPermissions(root, cfg.Config, n.Calls, denied...)
			n.Rules, n.Unfixable = append(n.Rules, rules...), append(n.Unfixable, rest...)
		}
		out.Tasks = append(out.Tasks, n)
	}
	writeJSON(w, http.StatusOK, out)
}

// usesClaude reports whether a task routes to claude.
func (s *Server) usesClaude(tasks []model.Task) bool {
	// A router that does not load leaves the key's own prefix.
	rtr, _ := router.Load(s.paths.RouterYAML())
	return slices.ContainsFunc(tasks, func(t model.Task) bool {
		if e, ok := rtr[t.Model]; ok {
			return e.Backend == model.BackendClaude
		}
		return strings.HasPrefix(t.Model, "claude")
	})
}

func (s *Server) handleRetryAllowed(w http.ResponseWriter, r *http.Request) {
	body, ok := s.steerGate(w, r)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if missing := doctor.NotGranted(s.paths.Root, body.Rules); len(missing) > 0 {
		writeJSON(w, http.StatusConflict, errorPayload{Detail: "not granted, so nothing changed: " + strings.Join(missing, ", ")})
		return
	}
	// Read before the refusals: a task that moves after this is left alone.
	view, err := s.loadTasks(r.Context())
	if err != nil {
		s.failRead(w, "retry allowed", err)
		return
	}
	seen := 0
	for _, t := range view.Tasks {
		if t.ID == id {
			seen = project.Marks(t.Comments)
		}
	}
	events, err := s.state.AllEvents(r.Context(), 0)
	if err != nil {
		s.failRead(w, "retry allowed", err)
		return
	}
	// What is tried again is this task's refusals: the rules sent must cover
	// every one of them that a rule can.
	e, denied := project.LatestDenials(events)[id]
	cfg, _ := config.Load(s.paths.ConfigYAML, s.paths.Root)
	asked, _ := doctor.DeniedPermissions(s.paths.Root, cfg.Config, project.RefusedCalls(e))
	var uncovered []string
	for _, rule := range asked {
		if !slices.Contains(body.Rules, rule.Rule) {
			uncovered = append(uncovered, rule.Rule)
		}
	}
	switch {
	case !denied || len(asked) == 0:
		writeJSON(w, http.StatusConflict, errorPayload{Detail: id + " was refused nothing a rule unblocks, so nothing changed"})
		return
	case len(uncovered) > 0:
		writeJSON(w, http.StatusConflict, errorPayload{Detail: id + " also asked for " + strings.Join(uncovered, ", ") + ", so nothing changed"})
		return
	}
	res, err := s.steerFor(body.Client).AllowedRetry(r.Context(), id, body.Rules, denied, seen)
	if err != nil {
		s.steerFailed(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
