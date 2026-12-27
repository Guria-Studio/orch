package show

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
)

// branch is one component's input schema, closed (additionalProperties
// false) and discriminated by a const on component.
func branch(component string) *jsonschema.Schema {
	props := properties(component)
	props["component"] = &jsonschema.Schema{Type: "string", Const: jsonschema.Ptr[any](component)}
	b := &jsonschema.Schema{
		Type:                 "object",
		Properties:           props,
		Required:             []string{"component"},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}
	b.Required = append(b.Required, required[component]...)
	return b
}

// required is the fields each component must have besides component.
var required = map[string][]string{
	Options: {"question", "choices"},
	Chart:   {"kind", "labels", "series"},
	Table:   {"columns", "rows"},
}

// properties is a component's fields other than component, each with its
// caps. Unknown components have none.
func properties(component string) map[string]*jsonschema.Schema {
	str := func(minLen, maxLen int, desc string) *jsonschema.Schema {
		return &jsonschema.Schema{Type: "string", MinLength: jsonschema.Ptr(minLen), MaxLength: jsonschema.Ptr(maxLen), Description: desc}
	}
	switch component {
	case Tasks:
		list := func(desc string) *jsonschema.Schema {
			return &jsonschema.Schema{Type: "array", Items: str(1, MaxFilterLen, ""), MaxItems: jsonschema.Ptr(MaxFilterItems), Description: desc}
		}
		return map[string]*jsonschema.Schema{
			"filter": {
				Type:        "object",
				Description: "tasks: which tasks to show, as orch_list_tasks filters them; none shows every task",
				Properties: map[string]*jsonschema.Schema{
					"status":    list("only these statuses (backlog, todo, in-progress, done, blocked)"),
					"ids":       list("only these task ids"),
					"milestone": str(1, MaxFilterLen, "only this phase: 2, F2 or Phase 2"),
					"ready":     {Type: "boolean", Description: "only tasks that could be dispatched now"},
				},
				AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
			},
			"limit": {
				Type: "integer", Minimum: jsonschema.Ptr(1.0), Maximum: jsonschema.Ptr(float64(MaxTaskRows)),
				Description: fmt.Sprintf("tasks: at most this many rows (1..%d)", MaxTaskRows),
			},
		}
	case Options:
		return map[string]*jsonschema.Schema{
			"question": str(1, MaxQuestionLen, "options: the decision to put to the operator"),
			"choices": {
				Type: "array", Items: str(1, MaxChoiceLen, ""),
				MinItems: jsonschema.Ptr(MinChoices), MaxItems: jsonschema.Ptr(MaxChoices),
				Description: fmt.Sprintf("options: %d to %d answers, as the operator should read them", MinChoices, MaxChoices),
			},
		}
	case Estimate:
		return map[string]*jsonschema.Schema{
			"only": str(1, MaxOnlyLen, "estimate: as `orch run --only`, only tasks whose id matches this glob (F2.*)"),
			"max_tasks": {
				Type: "integer", Minimum: jsonschema.Ptr(0.0),
				Description: "estimate: as `orch run --max-tasks`, at most this many tasks; 0 means no limit",
			},
		}
	case Spend:
		return map[string]*jsonschema.Schema{
			"days": {
				Type: "integer", Minimum: jsonschema.Ptr(float64(MinSpendDays)), Maximum: jsonschema.Ptr(float64(MaxSpendDays)),
				Description: fmt.Sprintf("spend: the last this many UTC days, today included (%d..%d, default %d)", MinSpendDays, MaxSpendDays, DefaultSpendDays),
			},
		}
	case Permissions:
		return map[string]*jsonschema.Schema{
			"task": str(1, MaxFilterLen, "permissions: only what this task was refused"),
		}
	case Chart:
		return map[string]*jsonschema.Schema{
			"title": agentTitle(),
			"kind": {
				Type: "string", Enum: []any{KindBar, KindLine},
				Description: "chart: bar or line",
			},
			"labels": {
				Type: "array", Items: str(0, MaxCellLen, ""),
				MinItems: jsonschema.Ptr(1), MaxItems: jsonschema.Ptr(MaxPoints),
				Description: fmt.Sprintf("chart: the x axis, 1 to %d labels in order", MaxPoints),
			},
			"series": {
				Type: "array",
				Items: &jsonschema.Schema{
					Type: "object",
					Properties: map[string]*jsonschema.Schema{
						"name": str(1, MaxCellLen, "the series' name, shown in the legend"),
						"values": {
							Type: "array", Items: &jsonschema.Schema{Type: "number"}, MaxItems: jsonschema.Ptr(MaxPoints),
							Description: "one number per label, in the labels' order",
						},
					},
					Required:             []string{"name", "values"},
					AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
				},
				MinItems: jsonschema.Ptr(1), MaxItems: jsonschema.Ptr(MaxSeries),
				Description: fmt.Sprintf("chart: 1 to %d series, each with as many values as labels", MaxSeries),
			},
		}
	case Table:
		return map[string]*jsonschema.Schema{
			"title": agentTitle(),
			"columns": {
				Type: "array", Items: str(0, MaxCellLen, ""),
				MinItems: jsonschema.Ptr(1), MaxItems: jsonschema.Ptr(MaxColumns),
				Description: fmt.Sprintf("table: 1 to %d column names", MaxColumns),
			},
			"rows": {
				Type:        "array",
				Items:       &jsonschema.Schema{Type: "array", Items: str(0, MaxCellLen, ""), MaxItems: jsonschema.Ptr(MaxColumns)},
				MaxItems:    jsonschema.Ptr(MaxRows),
				Description: fmt.Sprintf("table: at most %d rows, each as many text cells (at most %d characters) as columns", MaxRows, MaxCellLen),
			},
		}
	}
	return map[string]*jsonschema.Schema{}
}

// agentTitle is the optional heading of a Chart or a Table: one schema for
// both, so the advertised flat schema holds the same title for each; a new
// value per call, since a schema tree may not share a node.
func agentTitle() *jsonschema.Schema {
	return &jsonschema.Schema{Type: "string", MaxLength: jsonschema.Ptr(MaxCellLen), Description: "chart, table: a heading, shown as text"}
}

// Schema is the strict input schema of the named components: a oneOf of
// one closed branch per component. The orch_show handler checks every call
// against it (Validate) before anything is resolved or sent.
func Schema(components ...string) *jsonschema.Schema {
	s := &jsonschema.Schema{Type: "object"}
	for _, c := range components {
		s.OneOf = append(s.OneOf, branch(c))
	}
	return s
}

// componentHelp says what each component is, in the advertised schema.
var componentHelp = map[string]string{
	Tasks:       "the project's tasks, figures from orch",
	Options:     "a decision for the operator, who answers with a click",
	Estimate:    "what the next run would cost and take, figures from orch",
	Spend:       "what the project spent per provider and day, figures from orch",
	Chart:       "bars or lines of figures the agent supplies, marked as the agent's",
	Table:       "columns and rows of text the agent supplies, marked as the agent's",
	Permissions: "what claude agents are missing or were refused, which only the operator can allow",
}

// ToolSchema is the schema orch_show advertises, which the go-sdk checks
// before the handler runs: one plain object holding every named
// component's fields, closed, with component an enum. It cannot be Schema
// itself: the Claude API refuses a tool whose input_schema has oneOf, anyOf
// or allOf at its root, and then fails every later request of the session
// (anthropics/claude-code#45106). What it cannot say — that a field belongs
// to another component, that options needs its question — Validate says.
func ToolSchema(components ...string) *jsonschema.Schema {
	props := map[string]*jsonschema.Schema{}
	for _, c := range components {
		maps.Copy(props, properties(c))
	}
	enum := make([]any, 0, len(components))
	what := make([]string, 0, len(components))
	for _, c := range components {
		enum = append(enum, c)
		what = append(what, c+" ("+componentHelp[c]+")")
	}
	props["component"] = &jsonschema.Schema{
		Type: "string", Enum: enum,
		Description: "which component to draw: " + strings.Join(what, ", "),
	}
	return &jsonschema.Schema{
		Type:                 "object",
		Properties:           props,
		Required:             []string{"component"},
		AdditionalProperties: &jsonschema.Schema{Not: &jsonschema.Schema{}},
	}
}

// Validate checks a tool call's arguments against the named components:
// at most MaxInputBytes, and exactly one of Schema's branches.
func Validate(raw json.RawMessage, components ...string) error {
	if len(raw) > MaxInputBytes {
		return fmt.Errorf("the input is %d bytes; at most %d", len(raw), MaxInputBytes)
	}
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		return fmt.Errorf("the input is not a JSON object: %w", err)
	}
	c, _ := v["component"].(string)
	if !slices.Contains(components, c) {
		return fmt.Errorf("component %q: one of %v", c, components)
	}
	rs, err := branch(c).Resolve(nil)
	if err != nil { // the catalog's own schema: cannot happen
		return err
	}
	if err := rs.Validate(v); err != nil {
		return fmt.Errorf("component %s: %w", c, err)
	}
	return nil
}
