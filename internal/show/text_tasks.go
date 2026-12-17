package show

import (
	"encoding/json"
	"fmt"
	"strings"
)

// textTasks is a Tasks component as text: one line per row, "and N more"
// when the cap left some out, and for no match what was asked for.
func textTasks(s Shown) string {
	var d TasksData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		return "Shown the tasks."
	}
	filter := describeFilter(d.Filter)
	if len(d.Rows) == 0 {
		if filter == "" {
			return "No tasks match: the project has none."
		}
		return "No tasks match " + filter + "."
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Shown in the operator's chat: %d of %d tasks", len(d.Rows), d.Total)
	if filter != "" {
		fmt.Fprintf(&b, " matching %s", filter)
	}
	b.WriteString(".\n")
	for _, r := range d.Rows {
		fmt.Fprintf(&b, "%s — %s (%s)\n", r.ID, r.Title, r.Status)
	}
	if more := d.Total - len(d.Rows); more > 0 {
		fmt.Fprintf(&b, "and %d more", more)
	}
	return strings.TrimSuffix(b.String(), "\n")
}

// describeFilter names a filter in words: "status blocked or todo,
// milestone F2"; "" for none.
func describeFilter(f TaskFilter) string {
	var parts []string
	if len(f.Status) > 0 {
		parts = append(parts, "status "+strings.Join(f.Status, " or "))
	}
	if len(f.IDs) > 0 {
		parts = append(parts, "ids "+strings.Join(f.IDs, ", "))
	}
	if f.Milestone != "" {
		parts = append(parts, "milestone "+f.Milestone)
	}
	if f.Ready {
		parts = append(parts, "ready to dispatch")
	}
	return strings.Join(parts, ", ")
}
