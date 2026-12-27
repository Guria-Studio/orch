package doctor

import (
	"context"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/acpgate"
)

// CheckACPApproval says which ACP agents the tasks use, the command each runs
// with and whether the person approved it. False when they use none.
func CheckACPApproval(ctx context.Context, root, configPath string, uses []acpgate.Use) (Check, bool) {
	agents := acpgate.Agents(ctx, root, configPath, uses)
	if len(agents) == 0 {
		return Check{}, false
	}
	c := Check{Name: "acp.approval", Status: StatusOK}
	var detail, fix []string
	for _, a := range agents {
		line := fmt.Sprintf("%s (`%s`): ", a.Agent, a.Command)
		switch {
		case a.Approved:
			line += "approved"
		case a.Problem != "":
			line += "cannot be approved: " + a.Problem
		default:
			line += "not approved, and orch allows everything it asks for"
			fix = append(fix, "`"+a.ApproveCommand+"`")
		}
		if len(a.BlockedTasks) > 0 {
			line += "; waiting: " + strings.Join(a.BlockedTasks, ", ")
		}
		if !a.Approved {
			c.Status = StatusWarn
		}
		detail = append(detail, line)
	}
	c.Detail = strings.Join(detail, ". ")
	if len(fix) > 0 {
		c.Remediation = "Run " + strings.Join(fix, ", ") + "."
	}
	return c, true
}
