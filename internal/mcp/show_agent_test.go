package mcp

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/show"
)

// F11: the agent's chart and table pass through to the window as its own
// data, under the "Data from the agent" mark; lengths JSON Schema cannot
// compare are checked here, before anything reaches the bridge.

func TestAChartWhoseSeriesDoesNotMatchItsLabelsNeverReachesTheBridge(t *testing.T) {
	chat := newFakeChat(t)
	cs, _ := newShowSession(t, chat)
	for name, args := range map[string]map[string]any{
		"fewer values": {"component": "chart", "kind": "bar", "labels": []string{"a", "b", "c"},
			"series": []any{map[string]any{"name": "ok", "values": []float64{1, 2, 3}}, map[string]any{"name": "short", "values": []float64{1, 2}}}},
		"more values": {"component": "chart", "kind": "line", "labels": []string{"a"},
			"series": []any{map[string]any{"name": "long", "values": []float64{1, 2}}}},
	} {
		res := callShow(t, cs, args)
		if !res.IsError {
			t.Errorf("%s: not an error: %s", name, resultText(res))
			continue
		}
		if text := resultText(res); !strings.Contains(text, "values") || !strings.Contains(text, "labels") {
			t.Errorf("%s: error %q does not name values and labels", name, text)
		}
	}
	chat.none(t)
}

func TestATableRowWithTheWrongCellCountNeverReachesTheBridge(t *testing.T) {
	chat := newFakeChat(t)
	cs, _ := newShowSession(t, chat)
	for name, args := range map[string]map[string]any{
		"fewer cells": {"component": "table", "columns": []string{"a", "b", "c"}, "rows": [][]string{{"1", "2", "3"}, {"1", "2"}}},
		"more cells":  {"component": "table", "columns": []string{"a"}, "rows": [][]string{{"1", "2"}}},
	} {
		res := callShow(t, cs, args)
		if !res.IsError {
			t.Errorf("%s: not an error: %s", name, resultText(res))
			continue
		}
		if text := resultText(res); !strings.Contains(text, "row 2") && !strings.Contains(text, "row 1") {
			t.Errorf("%s: error %q does not name the row", name, text)
		}
	}
	chat.none(t)
}

func TestAChartReachesTheBridgeAsTheAgentsData(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	cs, _ := newShowSession(t, chat)
	res := callShow(t, cs, map[string]any{
		"component": "chart", "kind": "bar", "title": "<img src=x onerror=alert(1)>",
		"labels": []string{"mon", "tue", "wed", "thu", "fri"},
		"series": []any{
			map[string]any{"name": "passed", "values": []float64{10, 12, 9, 14, 1e300}},
			map[string]any{"name": "[x](javascript:alert(1))", "values": []float64{0, 1, -2, 0.5, 3}},
		},
	})
	if res.IsError {
		t.Fatalf("error: %s", resultText(res))
	}
	s := <-got
	if s.Component != show.Chart || s.Source != show.SourceAgent || s.V != show.Version || s.Wait || s.At == "" {
		t.Errorf("shown = %+v", s)
	}
	var d show.ChartData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		t.Fatal(err)
	}
	if d.Kind != "bar" || d.Title != "<img src=x onerror=alert(1)>" || len(d.Labels) != 5 || len(d.Series) != 2 || d.Series[0].Values[4] != 1e300 || d.Series[1].Name != "[x](javascript:alert(1))" {
		t.Errorf("data = %+v", d)
	}
	text := resultText(res)
	if !strings.HasPrefix(text, "Data from the agent:") {
		t.Errorf("text = %q, want it to start with \"Data from the agent:\"", text)
	}
	for _, want := range []string{"passed", "[x](javascript:alert(1))", "mon", "fri", "10", "-2"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

func TestATableReachesTheBridgeAsTheAgentsData(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	cs, _ := newShowSession(t, chat)
	res := callShow(t, cs, map[string]any{
		"component": "table", "title": "Flaky tests",
		"columns": []string{"test", "runs", "fails"},
		"rows":    [][]string{{"TestA", "10", "2"}, {"<script>alert(1)</script>", "3", "0"}},
	})
	if res.IsError {
		t.Fatalf("error: %s", resultText(res))
	}
	s := <-got
	if s.Component != show.Table || s.Source != show.SourceAgent {
		t.Errorf("shown = %+v", s)
	}
	var d show.TableData
	if err := json.Unmarshal(s.Data, &d); err != nil {
		t.Fatal(err)
	}
	if d.Title != "Flaky tests" || len(d.Columns) != 3 || len(d.Rows) != 2 || d.Rows[1][0] != "<script>alert(1)</script>" {
		t.Errorf("data = %+v", d)
	}
	text := resultText(res)
	if !strings.HasPrefix(text, "Data from the agent:") {
		t.Errorf("text = %q", text)
	}
	for _, want := range []string{"Flaky tests", "test", "fails", "TestA", "<script>alert(1)</script>"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
}

// NFR-1/NFR-2: hostile inputs are refused before the bridge, whatever the
// advertised schema let through.
func TestHostileAgentDataNeverReachesTheBridge(t *testing.T) {
	chat := newFakeChat(t)
	cs, _ := newShowSession(t, chat)
	long := strings.Repeat("x", show.MaxCellLen+1)
	for name, args := range map[string]map[string]any{
		"a colour":         {"component": "chart", "kind": "bar", "labels": []string{"a"}, "series": []any{map[string]any{"name": "x", "values": []float64{1}, "color": "url(javascript:alert(1))"}}},
		"a value as text":  {"component": "chart", "kind": "bar", "labels": []string{"a"}, "series": []any{map[string]any{"name": "x", "values": []any{"Infinity"}}}},
		"an html cell":     {"component": "table", "columns": []string{"c"}, "rows": []any{[]any{map[string]any{"__html": "<b>x</b>"}}}},
		"a long cell":      {"component": "table", "columns": []string{"c"}, "rows": [][]string{{long}}},
		"kind pie":         {"component": "chart", "kind": "pie", "labels": []string{"a"}, "series": []any{map[string]any{"name": "x", "values": []float64{1}}}},
		"a table on chart": {"component": "chart", "kind": "bar", "labels": []string{"a"}, "series": []any{map[string]any{"name": "x", "values": []float64{1}}}, "columns": []string{"c"}},
	} {
		if res := callShow(t, cs, args); !res.IsError {
			t.Errorf("%s: not an error: %s", name, resultText(res))
		}
	}
	chat.none(t)
}
