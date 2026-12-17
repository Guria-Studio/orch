// Package show is the catalog of components an agent in the desktop chat
// can draw with the orch_show MCP tool (docs/arch/004-generative-ui.md, C1):
// what each component's input is (Schema), the payload the window draws
// (Shown and the per-component data), the size caps, the plain-text result
// the agent reads (Text), and the side channel between `orch mcp` and the
// chat session that started it (Bridge, Dial). It knows no project and no
// database: `orch mcp` resolves a component's figures, the chat draws them.
package show

import (
	"encoding/json"
	"time"
)

// Component names: the `component` field of the tool's input and of Shown.
const (
	Tasks   = "tasks"   // the project's tasks, resolved from orch's state
	Options = "options" // a question for the operator, answered with a click
)

// Caps (PRD 004 NFR-2). The schema, the bridge and the resolves read these;
// no other place spells a limit.
const (
	MaxInputBytes  = 64 << 10  // a tool call's arguments
	MaxLineBytes   = 128 << 10 // one line on the bridge
	MaxTaskRows    = 200       // rows of a Tasks component
	MaxFilterItems = 200       // entries of a Tasks filter's status or ids
	MaxFilterLen   = 100       // one status, id or milestone in a filter
	MinChoices     = 2
	MaxChoices     = 8
	MaxChoiceLen   = 200
	MaxQuestionLen = 500
	WaitTimeout    = 10 * time.Minute // how long an Options waits for the operator
)

// Version is the payload version every Shown carries.
const Version = 1

// Sources of a component's data.
const (
	SourceOrch  = "orch"  // figures read from orch's state
	SourceAgent = "agent" // text the agent wrote
)

// Outcomes of a request on the bridge.
const (
	OutcomeShown     = "shown"     // a plain component was drawn
	OutcomeChosen    = "chosen"    // the operator picked a choice
	OutcomeDismissed = "dismissed" // the operator picked "None of these"
	OutcomeCancelled = "cancelled" // the turn, the session or the agent ended the wait
	OutcomeTimedOut  = "timed_out" // WaitTimeout passed
)

// Dismiss is the answer an Options takes for "None of these".
const Dismiss = "dismiss"

// Shown is one component as the window draws it.
type Shown struct {
	ID        string          `json:"id"` // set by the chat session
	Component string          `json:"component"`
	V         int             `json:"v"`      // payload version, Version
	At        string          `json:"at"`     // UTC, state.FormatTS
	Source    string          `json:"source"` // SourceOrch | SourceAgent
	Wait      bool            `json:"wait,omitempty"`
	Data      json.RawMessage `json:"data"`
}

// TasksData is a Tasks component: the filter it was asked for, how many
// tasks matched, and at most MaxTaskRows of them.
type TasksData struct {
	Filter TaskFilter `json:"filter"`
	Total  int        `json:"total"` // matches before the cap
	Rows   []TaskRow  `json:"rows"`
}

// TaskFilter selects tasks as orch_list_tasks does.
type TaskFilter struct {
	Status    []string `json:"status,omitempty"`
	IDs       []string `json:"ids,omitempty"`
	Milestone string   `json:"milestone,omitempty"`
	Ready     bool     `json:"ready,omitempty"`
}

// TaskRow is one task of a Tasks component, its status hydrated.
type TaskRow struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	Phase  int    `json:"phase"`
	Deps   int    `json:"deps"`
}

// OptionsData is an Options component.
type OptionsData struct {
	Question string   `json:"question"`
	Choices  []Choice `json:"choices"` // ids "1".."n" in order, labels as written
}

// Choice is one answer an Options offers.
type Choice struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

// TasksIn is the tool's input for a Tasks component.
type TasksIn struct {
	Component string      `json:"component"`
	Filter    *TaskFilter `json:"filter,omitempty"`
	Limit     int         `json:"limit,omitempty"`
}

// OptionsIn is the tool's input for an Options component.
type OptionsIn struct {
	Component string   `json:"component"`
	Question  string   `json:"question"`
	Choices   []string `json:"choices"`
}
