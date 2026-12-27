package doctor

import (
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/acpgate"
)

// CheckACPCommands is what an acp route needs on this machine: the program
// that starts each agent the tasks use, from config.yaml's acp.agents or the
// ACP registry snapshot (npx, uvx, a binary). False when they use none. An
// agent no task names, only reachable by escalation or hand-over, is a warning.
func CheckACPCommands(root string, configured map[string][]string, uses []acpgate.Use) (Check, bool) {
	var ids []string
	own := map[string]bool{}
	for _, u := range uses {
		if _, seen := own[u.Agent]; !seen {
			ids = append(ids, u.Agent)
		}
		own[u.Agent] = own[u.Agent] || u.Task != ""
	}
	if len(ids) == 0 {
		return Check{}, false
	}
	reg, _ := acp.EmbeddedRegistry()
	c := Check{Name: "backend.acp.agents", Status: StatusOK}
	var detail []string
	for _, id := range ids {
		argv, err := acp.Command(id, configured, reg, exec.LookPath)
		if err == nil {
			program := argv[0]
			// A relative path runs in the task's checkout of the project.
			if strings.ContainsRune(program, filepath.Separator) && !filepath.IsAbs(program) {
				program = filepath.Join(root, program)
			}
			_, err = exec.LookPath(program)
		}
		if err == nil {
			detail = append(detail, id+": "+argv[0]+" found")
			continue
		}
		detail = append(detail, id+": "+err.Error())
		c.Remediation = "Install the program each agent starts with, or set acp.agents.<id> in config.yaml."
		if own[id] {
			c.Status = StatusError
		} else if c.Status == StatusOK {
			c.Status = StatusWarn
		}
	}
	c.Detail = strings.Join(detail, ". ")
	return c, true
}
