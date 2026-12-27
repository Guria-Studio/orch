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

	"github.com/Guria-Studio/orch/internal/estimate"
)

// Component names: the `component` field of the tool's input and of Shown.
const (
	Tasks    = "tasks"    // the project's tasks, resolved from orch's state
	Options  = "options"  // a question for the operator, answered with a click
	Estimate = "estimate" // what the next run would cost and take, as `orch estimate` computes it
	Spend    = "spend"    // what the project spent, per provider and UTC day
	Chart    = "chart"    // the agent's own figures, as bars or lines
	Table    = "table"    // the agent's own columns and rows, as text
	// Permissions is what claude agents are missing or were refused; the
	// window reads it from orch itself and only the person's click allows.
	Permissions = "permissions"
)

// Components is every component of the catalog, the ones the bridge lets
// through to the chat.
var Components = []string{Tasks, Options, Estimate, Spend, Chart, Table, Permissions}

// Caps (PRD 004 NFR-2). The schema, the bridge and the resolves read these;
// no other place spells a limit.
const (
	MaxInputBytes    = 64 << 10  // a tool call's arguments
	MaxLineBytes     = 128 << 10 // one line on the bridge
	MaxTaskRows      = 200       // rows of a Tasks component
	MaxFilterItems   = 200       // entries of a Tasks filter's status or ids
	MaxFilterLen     = 100       // one status, id or milestone in a filter
	MinChoices       = 2
	MaxChoices       = 8
	MaxChoiceLen     = 200
	MaxQuestionLen   = 500
	MaxOnlyLen       = 200 // an Estimate's --only glob
	MinSpendDays     = 1
	MaxSpendDays     = 90
	DefaultSpendDays = 14
	MaxSeries        = 8                // series of a Chart
	MaxPoints        = 366              // labels of a Chart, and values of each series
	MaxColumns       = 12               // columns of a Table
	MaxRows          = 200              // rows of a Table
	MaxCellLen       = 500              // a Table's cell, and any other string of a Chart or Table: title, label, series or column name
	WaitTimeout      = 10 * time.Minute // how long an Options waits for the operator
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

// EstimateData is an Estimate component: the selector it was asked for,
// `orch estimate`'s answer for it (point figures, confidence and past
// attempts; no range, arch 004 D8), and whether a run holds the project now.
type EstimateData struct {
	Only     string            `json:"only,omitempty"`
	MaxTasks int               `json:"max_tasks,omitempty"`
	Estimate estimate.Estimate `json:"estimate"`
	Running  bool              `json:"running"`
}

// SpendData is a Spend component: the project's recorded spend per UTC day
// and backend over Days days ending today, From and To inclusive.
type SpendData struct {
	Days   int                `json:"days"`
	From   string             `json:"from"`   // UTC date, 2006-01-02
	To     string             `json:"to"`     // UTC date, 2006-01-02
	Totals map[string]float64 `json:"totals"` // backend → USD over the period
	Daily  []SpendDay         `json:"daily"`  // every day of the period, oldest first, empty ones included
}

// SpendDay is one UTC day of a Spend component.
type SpendDay struct {
	Day       string             `json:"day"`        // 2006-01-02
	ByBackend map[string]float64 `json:"by_backend"` // backend → USD, only backends that spent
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

// EstimateIn is the tool's input for an Estimate component: `orch run`'s
// --only and --max-tasks.
type EstimateIn struct {
	Component string `json:"component"`
	Only      string `json:"only,omitempty"`
	MaxTasks  int    `json:"max_tasks,omitempty"`
}

// SpendIn is the tool's input for a Spend component. Days 0 means
// DefaultSpendDays.
type SpendIn struct {
	Component string `json:"component"`
	Days      int    `json:"days,omitempty"`
}

// Chart kinds.
const (
	KindBar  = "bar"
	KindLine = "line"
)

// ChartData is a Chart component: the agent's own figures, one value per
// label in every series (PRD 004 FR-20). Nothing in it is orch's; the
// window draws it under the "Data from the agent" mark.
type ChartData struct {
	Kind   string   `json:"kind"` // KindBar | KindLine
	Title  string   `json:"title,omitempty"`
	Labels []string `json:"labels"`
	Series []Series `json:"series"`
}

// Series is one named line or set of bars of a Chart, as long as its labels.
type Series struct {
	Name   string    `json:"name"`
	Values []float64 `json:"values"`
}

// TableData is a Table component: the agent's own columns and rows, every
// cell text and every row as long as the columns (PRD 004 FR-21).
type TableData struct {
	Title   string     `json:"title,omitempty"`
	Columns []string   `json:"columns"`
	Rows    [][]string `json:"rows"`
}

// PermissionsData is a Permissions component: the task to look at, if one.
// It carries no rule: the window reads them from the dashboard API.
type PermissionsData struct {
	Task string `json:"task,omitempty"`
}

// PermissionsIn is the tool's input for a Permissions component.
type PermissionsIn struct {
	Component string `json:"component"`
	Task      string `json:"task,omitempty"`
}

// ChartIn is the tool's input for a Chart component.
type ChartIn struct {
	Component string `json:"component"`
	ChartData
}

// TableIn is the tool's input for a Table component.
type TableIn struct {
	Component string `json:"component"`
	TableData
}
