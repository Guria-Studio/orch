package doctor

import (
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/pyfmt"
	"github.com/Guria-Studio/orch/internal/router"
)

// CheckHandover warns about a written hand-over target of a small route (F29)
// that is neither a claude nor a codex route: a small route's
// escalation_model, or a key of supervision.handover_to. With no small route,
// or nothing written, there is no check to report and ok is false.
func CheckHandover(cfg config.Config, r router.Router) (check Check, ok bool) {
	const name = "config.handover"
	var small, written int
	var odd []string
	target := func(source, key string) {
		written++
		e, found := r[key]
		switch {
		case !found:
			odd = append(odd, source+" "+pyfmt.Quote(key)+", which is not a route")
		case e.Backend != model.BackendClaude && e.Backend != model.BackendCodex:
			odd = append(odd, source+" "+pyfmt.Quote(key)+", backend "+string(e.Backend))
		}
	}
	for _, key := range r.Keys() {
		if !r.SmallTasks(key) {
			continue
		}
		small++
		if to := r[key].EscalationModel; to != nil {
			target("entry "+pyfmt.Quote(key)+" has escalation_model", *to)
		}
	}
	if small == 0 {
		return Check{}, false
	}
	for _, key := range cfg.Supervision.HandoverTo {
		target("supervision.handover_to names", key)
	}
	switch {
	case written == 0:
		return Check{}, false
	case len(odd) == 0:
		return Check{Name: name, Status: StatusOK, Detail: "every written hand-over target is a claude or codex route"}, true
	}
	return Check{
		Name:   name,
		Status: StatusWarn,
		Detail: strings.Join(odd, "; "),
		Remediation: "Point each one at a claude or codex route that is not task_size: small. " +
			"A target that is small or is not a route is skipped at run time.",
	}, true
}
