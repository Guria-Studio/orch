package verify

import (
	"context"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/model"
)

// What verify_test.go, an external test package since engine.FromProject
// builds a Verifier (engine imports verify, so a test of verify that drives
// engine.OneShot cannot live inside it), reaches of the unexported.
var (
	ReadyPoll = &readyPoll
	WithRules = withRules
	Run       = run
)

// Checklist is checklist's text.
func Checklist(dir, configured string) string {
	list, _ := checklist(dir, configured, guard.Checkout{})
	return list
}

// Reviewer is v.reviewer.
func Reviewer(v Verifier, writer model.Backend) model.Backend {
	b, _ := v.reviewer(context.Background(), writer)
	return b
}

// Rules is v.rules.
func Rules(v Verifier, taskID, dir string, changed []string) []knowledge.Lesson {
	rules, _ := v.rules(taskID, dir, changed, guard.Checkout{})
	return rules
}
