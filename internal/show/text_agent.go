package show

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// agentPrefix starts the text of every component whose data the agent
// supplied: the agent reads back its own figures, never orch's.
const agentPrefix = "Data from the agent: "

// textAgent is a Chart or a Table as text: what the agent sent, restated
// (PRD 004 FR-20, FR-21), after "Data from the agent:".
func textAgent(s Shown) string {
	switch s.Component {
	case Chart:
		var d ChartData
		if err := json.Unmarshal(s.Data, &d); err != nil {
			return agentPrefix + "shown a chart."
		}
		return textChart(d)
	case Table:
		var d TableData
		if err := json.Unmarshal(s.Data, &d); err != nil {
			return agentPrefix + "shown a table."
		}
		return textTable(d)
	}
	return agentPrefix + "shown a " + s.Component + "."
}

// textChart is "Data from the agent: shown in the operator's chat a bar
// chart …", then the labels and one line per series.
func textChart(d ChartData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%sshown in the operator's chat a %s chart%s with %d series over %d labels.\n",
		agentPrefix, d.Kind, titled(d.Title), len(d.Series), len(d.Labels))
	fmt.Fprintf(&b, "Labels: %s", strings.Join(d.Labels, ", "))
	for _, s := range d.Series {
		vals := make([]string, len(s.Values))
		for i, v := range s.Values {
			vals[i] = strconv.FormatFloat(v, 'g', -1, 64)
		}
		fmt.Fprintf(&b, "\n%s: %s", s.Name, strings.Join(vals, ", "))
	}
	return b.String()
}

// textTable is "Data from the agent: shown in the operator's chat a table
// …", then the columns and one line per row, cells split by " | ".
func textTable(d TableData) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%sshown in the operator's chat a table%s with %d columns and %d rows.\n",
		agentPrefix, titled(d.Title), len(d.Columns), len(d.Rows))
	b.WriteString(strings.Join(d.Columns, " | "))
	for _, r := range d.Rows {
		b.WriteString("\n" + strings.Join(r, " | "))
	}
	return b.String()
}

func titled(title string) string {
	if title == "" {
		return ""
	}
	return fmt.Sprintf(" %q", title)
}
