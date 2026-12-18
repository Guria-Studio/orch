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

// F11: the agent's own chart and table, inside their caps (PRD 004 NFR-2).
func TestValidateAcceptsAChartAndATable(t *testing.T) {
	for _, in := range []string{
		`{"component":"chart","kind":"bar","title":"Coverage","labels":["a","b","c"],"series":[{"name":"x","values":[1,2,3]},{"name":"y","values":[0.5,-1,1e300]}]}`,
		`{"component":"chart","kind":"line","labels":["mon"],"series":[{"name":"x","values":[1]}]}`,
		`{"component":"table","title":"Flaky tests","columns":["test","runs","fails"],"rows":[["a","10","2"],["b","3","0"]]}`,
		`{"component":"table","columns":["only"],"rows":[]}`,
	} {
		if err := Validate(json.RawMessage(in), Components...); err != nil {
			t.Errorf("Validate(%s) = %v, want nil", in, err)
		}
	}
}

func TestValidateRefusesAChartOrTableOverItsCaps(t *testing.T) {
	series := func(n, points int) string {
		var b strings.Builder
		b.WriteString(`[`)
		for i := range n {
			if i > 0 {
				b.WriteString(",")
			}
			b.WriteString(`{"name":"s","values":[`)
			for j := range points {
				if j > 0 {
					b.WriteString(",")
				}
				b.WriteString("1")
			}
			b.WriteString(`]}`)
		}
		b.WriteString(`]`)
		return b.String()
	}
	labels := func(n int) string {
		return `[` + strings.TrimSuffix(strings.Repeat(`"l",`, n), ",") + `]`
	}
	columns := func(n int) string { return labels(n) }
	rows := func(n int) string {
		return `[` + strings.TrimSuffix(strings.Repeat(`["c"],`, n), ",") + `]`
	}
	long := strings.Repeat("x", MaxCellLen+1)
	deep := strings.Repeat("[", 5000) + strings.Repeat("]", 5000)
	for name, in := range map[string]string{
		"nine series":                 `{"component":"chart","kind":"bar","labels":["a"],"series":` + series(9, 1) + `}`,
		"367 points":                  `{"component":"chart","kind":"bar","labels":` + labels(367) + `,"series":` + series(1, 367) + `}`,
		"thirteen columns":            `{"component":"table","columns":` + columns(13) + `,"rows":[]}`,
		"201 rows":                    `{"component":"table","columns":["c"],"rows":` + rows(201) + `}`,
		"a 501-character cell":        `{"component":"table","columns":["c"],"rows":[["` + long + `"]]}`,
		"kind pie":                    `{"component":"chart","kind":"pie","labels":["a"],"series":[{"name":"x","values":[1]}]}`,
		"no series":                   `{"component":"chart","kind":"bar","labels":["a"],"series":[]}`,
		"no kind":                     `{"component":"chart","labels":["a"],"series":[{"name":"x","values":[1]}]}`,
		"no columns":                  `{"component":"table","columns":[],"rows":[]}`,
		"a value as a string":         `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":["1"]}]}`,
		"a NaN value":                 `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":["NaN"]}]}`,
		"a bare NaN":                  `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[NaN]}]}`,
		"an Infinity value":           `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[Infinity]}]}`,
		"a value over float64":        `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[1e400]}]}`,
		"a null value":                `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[null]}]}`,
		"a colour from the agent":     `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[1],"color":"red"}]}`,
		"a style on the chart":        `{"component":"chart","kind":"bar","style":"x","labels":["a"],"series":[{"name":"x","values":[1]}]}`,
		"a url on the table":          `{"component":"table","href":"javascript:alert(1)","columns":["c"],"rows":[]}`,
		"a number cell":               `{"component":"table","columns":["c"],"rows":[[1]]}`,
		"a nested cell":               `{"component":"table","columns":["c"],"rows":[[["x"]]]}`,
		"an object cell":              `{"component":"table","columns":["c"],"rows":[[{"html":"<b>x</b>"}]]}`,
		"deep nesting":                `{"component":"table","columns":["c"],"rows":` + deep + `}`,
		"a 501-character title":       `{"component":"table","title":"` + long + `","columns":["c"],"rows":[]}`,
		"a 501-character label":       `{"component":"chart","kind":"bar","labels":["` + long + `"],"series":[{"name":"x","values":[1]}]}`,
		"a 501-character series name": `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"` + long + `","values":[1]}]}`,
		"a 501-character column":      `{"component":"table","columns":["` + long + `"],"rows":[]}`,
		"rows on a chart":             `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[1]}],"rows":[]}`,
		"series on a table":           `{"component":"table","columns":["c"],"rows":[],"series":[]}`,
		"a tasks field on chart":      `{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[1]}],"limit":3}`,
	} {
		if err := Validate(json.RawMessage(in), Components...); err == nil {
			t.Errorf("%s: Validate accepted it", name)
		}
	}
}

// The advertised schema stays a plain object with the agent's components in
// it (anthropics/claude-code#45106), and takes a chart and a table.
func TestToolSchemaTakesAChartAndATable(t *testing.T) {
	s := ToolSchema(Components...)
	if s.OneOf != nil || s.AnyOf != nil || s.AllOf != nil {
		t.Fatal("the tool schema has a combinator at its root")
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{
		`{"component":"chart","kind":"bar","labels":["a"],"series":[{"name":"x","values":[1]}]}`,
		`{"component":"table","columns":["c"],"rows":[["v"]]}`,
	} {
		var v any
		_ = json.Unmarshal([]byte(in), &v)
		if err := rs.Validate(v); err != nil {
			t.Errorf("the tool schema refused %s: %v", in, err)
		}
	}
}

// Every branch resolves together: the strict oneOf of the whole catalog.
func TestSchemaOfTheWholeCatalogResolves(t *testing.T) {
	if _, err := Schema(Components...).Resolve(nil); err != nil {
		t.Fatal(err)
	}
}
