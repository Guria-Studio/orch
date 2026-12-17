package show

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateAcceptsEstimateAndSpend(t *testing.T) {
	for _, in := range []string{
		`{"component":"estimate"}`,
		`{"component":"estimate","only":"F2.*","max_tasks":3}`,
		`{"component":"estimate","max_tasks":0}`,
		`{"component":"spend"}`,
		`{"component":"spend","days":7}`,
		`{"component":"spend","days":90}`,
	} {
		if err := Validate(json.RawMessage(in), Tasks, Options, Estimate, Spend); err != nil {
			t.Errorf("Validate(%s) = %v, want nil", in, err)
		}
	}
}

// NFR-8: an orch-native component takes a selector, never figures.
func TestValidateRefusesEstimateAndSpendFigures(t *testing.T) {
	for name, in := range map[string]string{
		"zero days":                  `{"component":"spend","days":0}`,
		"91 days":                    `{"component":"spend","days":91}`,
		"days as a string":           `{"component":"spend","days":"x"}`,
		"a cost from the agent":      `{"component":"estimate","cost_usd":1}`,
		"daily rows from the agent":  `{"component":"spend","daily":[]}`,
		"negative max_tasks":         `{"component":"estimate","max_tasks":-1}`,
		"a spend field on estimate":  `{"component":"estimate","days":7}`,
		"an estimate field on spend": `{"component":"spend","only":"F2*"}`,
	} {
		if err := Validate(json.RawMessage(in), Tasks, Options, Estimate, Spend); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
}

func TestValidateAcceptsEachComponent(t *testing.T) {
	for _, in := range []string{
		`{"component":"tasks"}`,
		`{"component":"tasks","filter":{"status":["blocked"],"milestone":"F2","ready":true},"limit":5}`,
		`{"component":"options","question":"Which?","choices":["A","B"]}`,
	} {
		if err := Validate(json.RawMessage(in), Tasks, Options); err != nil {
			t.Errorf("Validate(%s) = %v, want nil", in, err)
		}
	}
}

func TestValidateRefusesWhatTheCatalogForbids(t *testing.T) {
	nine := `["1","2","3","4","5","6","7","8","9"]`
	long := `"` + strings.Repeat("x", MaxChoiceLen+1) + `"`
	huge := `{"component":"tasks","filter":{"ids":["` + strings.Repeat("x", MaxInputBytes) + `"]}}`
	for name, in := range map[string]string{
		"unknown component":         `{"component":"gantt"}`,
		"rows from the agent":       `{"component":"tasks","rows":[]}`,
		"one choice":                `{"component":"options","question":"Q","choices":["A"]}`,
		"nine choices":              `{"component":"options","question":"Q","choices":` + nine + `}`,
		"a 201-character choice":    `{"component":"options","question":"Q","choices":["A",` + long + `]}`,
		"no question":               `{"component":"options","choices":["A","B"]}`,
		"a tasks field on options":  `{"component":"options","question":"Q","choices":["A","B"],"limit":3}`,
		"an options field on tasks": `{"component":"tasks","question":"Q"}`,
		"limit over the cap":        `{"component":"tasks","limit":201}`,
		"an input over 64 KiB":      huge,
	} {
		if err := Validate(json.RawMessage(in), Tasks, Options); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
}

// A component the server was not built with is refused even if the catalog
// knows it.
func TestValidateOnlyTheNamedComponents(t *testing.T) {
	if err := Validate(json.RawMessage(`{"component":"options","question":"Q","choices":["A","B"]}`), Tasks); err == nil {
		t.Error("Validate accepted options with only tasks named")
	}
}

// The advertised schema is what an agent's model API reads: the Claude API
// refuses a tool whose input_schema has oneOf, anyOf or allOf at the top
// level, and every later request of the session fails with it
// (anthropics/claude-code#45106). So the root is a plain object, and the
// SDK still refuses what it can see is wrong before the handler runs.
func TestToolSchemaIsAPlainObject(t *testing.T) {
	s := ToolSchema(Tasks, Options)
	if s.Type != "object" || s.OneOf != nil || s.AnyOf != nil || s.AllOf != nil {
		t.Fatalf("tool schema root = %+v, want a plain object", s)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{`{"component":"gantt"}`, `{"component":"tasks","rows":[]}`, `{"component":"options","question":"Q","choices":["A"]}`} {
		var v any
		_ = json.Unmarshal([]byte(in), &v)
		if rs.Validate(v) == nil {
			t.Errorf("tool schema accepted %s", in)
		}
	}
	var v any
	_ = json.Unmarshal([]byte(`{"component":"tasks"}`), &v)
	if err := rs.Validate(v); err != nil {
		t.Errorf("tool schema refused a plain tasks input: %v", err)
	}
}

func TestSchemaIsAOneOfOfClosedBranches(t *testing.T) {
	s := Schema(Tasks, Options)
	if len(s.OneOf) != 2 {
		t.Fatalf("oneOf = %d branches, want 2", len(s.OneOf))
	}
	for _, b := range s.OneOf {
		if b.AdditionalProperties == nil || b.AdditionalProperties.Not == nil {
			t.Errorf("branch %v is open; want additionalProperties false", b.Properties["component"])
		}
	}
}
