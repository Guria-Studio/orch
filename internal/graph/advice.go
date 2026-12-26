package graph

import (
	"fmt"
	"strconv"

	"github.com/Guria-Studio/orch/internal/model"
)

// The size of a task for a small route (`task_size: small`), F28.
const (
	SmallMaxFiles = 3
	SmallMaxHours = 1
)

// The kinds Advise can emit.
const (
	KindSizeFiles       = "size.files"
	KindSizeEstimate    = "size.estimate"
	KindEstimateMissing = "estimate.missing"
)

// Advice is something worth a look before a run. It is neither an error nor a
// warning: the task runs, and no exit code depends on it. Validate does not
// return it, because its readers refuse an edit or fail a check on what it does.
type Advice struct {
	TaskID, Kind string
	// Value is what the task has and Limit what a small route takes, in files
	// or in hours. Both are 0 for KindEstimateMissing.
	Value, Limit float64
}

// Advise returns the advice for tasks, in their order. small says whether the
// route of a model takes small tasks only (router.Router.SmallTasks).
//
// A done task gets none, by the status it comes with: hydrate the tasks first
// where the runtime status is the one that counts.
func Advise(tasks []model.Task, small func(model string) bool) []Advice {
	var out []Advice
	for _, t := range tasks {
		// A task with no id is already an error of Validate.
		if t.ID == "" || t.Status == model.StatusDone {
			continue
		}
		if small(t.Model) {
			if n := len(t.Files); n > SmallMaxFiles {
				out = append(out, Advice{TaskID: t.ID, Kind: KindSizeFiles, Value: float64(n), Limit: SmallMaxFiles})
			}
			if t.EstimateHours > SmallMaxHours {
				out = append(out, Advice{TaskID: t.ID, Kind: KindSizeEstimate, Value: t.EstimateHours, Limit: SmallMaxHours})
			}
		}
		if t.EstimateHours <= 0 {
			out = append(out, Advice{TaskID: t.ID, Kind: KindEstimateMissing})
		}
	}
	return out
}

// Problem is the advice in the shape `orch validate` prints, with
// SeverityAdvice.
func (a Advice) Problem() Problem {
	p := Problem{TaskID: ref(a.TaskID), Kind: a.Kind, Severity: SeverityAdvice}
	value, limit := number(a.Value), number(a.Limit)
	switch a.Kind {
	case KindSizeFiles:
		p.Field = "files"
		p.Message = fmt.Sprintf("names %s files; a task for a small route names up to %s", value, limit)
		p.Remediation = ref(fmt.Sprintf("Split the task in its spec. `orch atomize` keeps the files of a task that is "+
			"already in tasks.json: change those with `orch task edit --id %s --files a,b`.", a.TaskID))
	case KindSizeEstimate:
		p.Field = "estimateHours"
		p.Message = fmt.Sprintf("is estimated at %sh; a task for a small route takes up to %sh", value, limit)
		p.Remediation = ref("Split the task in its spec.")
	case KindEstimateMissing:
		p.Field = "estimateHours"
		p.Message = "has no estimate; its agent gets the default time limit"
		p.Remediation = ref(fmt.Sprintf("Write `- **Estimate**: 1h` in the task's spec, or run "+
			"`orch task edit --id %s --estimate 1`.", a.TaskID))
	}
	return p
}

// number writes 2 as "2" and 1.5 as "1.5".
func number(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
