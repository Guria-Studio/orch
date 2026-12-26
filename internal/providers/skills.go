package providers

import "github.com/Guria-Studio/orch/internal/model"

// The answers of SkillsOff.
const (
	// SkillsOffAll: the person's skills, the project's and those the CLI
	// brings are all off.
	SkillsOffAll = "all"
	// SkillsOffPartial: some are off, and the rest stay.
	SkillsOffPartial = "partial"
	// SkillsOffNone: the CLI has no way orch can use, and every skill stays.
	SkillsOffNone = "none"
)

// SkillsOff says which skills the CLI of b leaves out when a route with
// `task_size: small` launches it (F28): a model that only executes gets its
// task and little else. Each adapter does it, in Argv or in Env, when
// Route.SmallTasks(). docs/CONFIG.md has the table, with the versions.
//
// Off means that the CLI does not offer them to the model. MCP servers and the
// project's CLAUDE.md or AGENTS.md stay.
func SkillsOff(b model.Backend) string {
	switch b {
	case model.BackendClaude, model.BackendCodex, model.BackendOpencode, model.BackendPi:
		return SkillsOffAll
	case model.BackendMuse:
		return SkillsOffPartial
	}
	return SkillsOffNone
}
