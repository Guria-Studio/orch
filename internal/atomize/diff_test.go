package atomize

import (
	"reflect"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// Ports TestRenderDiff. Python's own test for this function only checks
// substrings of the rendered output (it's a human-readable report, not a
// wire format), so parity here means the same sections and IDs appear —
// not byte-identical text. See RenderDiff's doc comment.
func TestRenderDiffAllBucketsPopulated(t *testing.T) {
	p := defaultParsedTask(nil)
	existing := model.TasksFile{Tasks: []model.Task{mustTask(t, `{
		"id": "F0.0.T0", "phase": 0, "title": "orphan", "status": "done",
		"model": "x", "dependencies": [], "estimateHours": 0, "files": [],
		"specRef": "", "comments": [], "description": "", "reason": ""
	}`)}}

	_, diff := MergeTasks(existing, []ParsedTask{p})
	parse := ParseResult{Tasks: []ParsedTask{p}, FilesScanned: []string{"x.md"}}

	out := RenderDiff(diff, parse)
	for _, want := range []string{"NUEVAS", "HUÉRFANAS", "F0.0.T0", "F1.1.T1"} {
		if !strings.Contains(out, want) {
			t.Errorf("RenderDiff output missing %q:\n%s", want, out)
		}
	}
}

func TestRenderDiffNothingToApply(t *testing.T) {
	out := RenderDiff(MergeDiff{}, ParseResult{})
	if !strings.Contains(out, "Nada que aplicar") {
		t.Errorf("expected 'Nada que aplicar' hint, got:\n%s", out)
	}
}

// The preview shows ten warnings. One that says a task is missing must not be
// left out for ten that name a field.
func TestRenderDiffShowsFirstTheWarningsThatLoseATask(t *testing.T) {
	var f1, tasks strings.Builder
	f1.WriteString("# F1 — Auth\n\n")
	for _, n := range strings.Fields("1 2 3 4 5 6 7 8 9 10 11") {
		f1.WriteString("### F1.1.T" + n + " — Uno\n\n- **Model:** a\n\n")
	}
	tasks.WriteString("# F2 — Pagos\n\n## F2.1 Cobros\n\n### F2.1.T1. Uno\n\n### F2.1.T2 — Dos\n\n**F2.1.T3 — Tres**\n\n### F1.1.T1 — Otra\n")
	parse, err := ParseFilesWith([]string{"f1.md", "f2.md"},
		map[string]string{"f1.md": f1.String(), "f2.md": tasks.String()}, ".", "")
	if err != nil {
		t.Fatal(err)
	}
	given := append([]string(nil), parse.Warnings...)

	_, rest, _ := strings.Cut(RenderDiff(MergeDiff{}, parse), "Parser warnings: 15\n")
	shown := strings.Split(rest, "\n")
	for i, want := range []string{
		"f2.md:5: encabezado no reconocido '### F2.1.T1. Uno'",
		"f2.md:9: task F2.1.T2: no se leyó: línea 9 (título de F2.1.T3 en negrita)",
		"task F1.1.T1 duplicada",
		// The others, in their order.
		"f1.md:5: task F1.1.T1:", "f1.md:9: task F1.1.T2:", "f1.md:13: task F1.1.T3:", "f1.md:17: task F1.1.T4:",
		"f1.md:21: task F1.1.T5:", "f1.md:25: task F1.1.T6:", "f1.md:29: task F1.1.T7:",
	} {
		if i >= len(shown) || !strings.HasPrefix(shown[i], "  · "+want) {
			t.Fatalf("line %d is not %q:\n%s", i+1, want, rest)
		}
	}
	if shown[10] != "  ... +5 más" {
		t.Errorf("after ten: %q", shown[10])
	}
	if !reflect.DeepEqual(parse.Warnings, given) {
		t.Errorf("RenderDiff changed the order of what it was given")
	}
}

func TestWhichWarningsLoseATask(t *testing.T) {
	for spec, loses := range map[string]bool{
		"### F1.1.T2 Dos\n":                        true,
		"## F1.1.T2 — Dos\n":                       true,
		"### F1.1.2 — Dos\n":                       true,
		"## F1.T2 — Dos\n":                         true,
		"###\u00a0F1.1.T2 — Dos\n":                 true,
		"### F1.1.T1 — Uno\n\n**F1.1.T2 — Dos**\n": true,
		"## F1.1 Sesiones\n":                       false,
		"### F1.1 — Sesiones\n":                    false,
		"# F1 score\n":                             false,
		"### F1.1.T1 — \n":                         false,
		"### F1.1.T1 — Uno\n\n- **Model:** a\n":    false,
		"### F1.1.T1 — Uno\n\n- **Foo**: a\n":      false,
	} {
		r := parseSpec("---\nphase: 1\n---\n" + spec)
		if len(r.Warnings) != 1 {
			t.Errorf("%q: warnings = %q, want one", spec, r.Warnings)
		} else if got := reLosesATask.MatchString(r.Warnings[0]); got != loses {
			t.Errorf("%q: loses a task = %v, want %v: %s", spec, got, loses, r.Warnings[0])
		}
	}
}
