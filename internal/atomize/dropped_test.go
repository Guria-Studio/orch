package atomize

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/templates"
)

const (
	droppedMark = "no se leyó"
	// The task's first own line is the seventh of the file.
	droppedHead = "# F1 — Auth\n\n### F1.1.T1 — Uno\n\nTexto.\n\n"

	filesForm = "los archivos, uno por línea entre backticks"
	twiceForm = "cada campo, una sola vez por task"
	hoursForm = "'- **Estimate**: 2h'"
)

func droppedIn(r ParseResult) []string {
	var out []string
	for _, w := range r.Warnings {
		if strings.Contains(w, droppedMark) {
			out = append(out, w)
		}
	}
	return out
}

func droppedWarning(line, problems, form string) string {
	return specName + ":" + line + ": task F1.1.T1: " + droppedMark + ": " + problems + ". Forma correcta: " + form
}

func fieldForm(label string) string {
	if key := fieldMap[strings.ToLower(label)]; key == "files" {
		return "'- **" + label + "**: `ruta`'"
	}
	return "'- **" + label + "**: valor'"
}

// droppedCase is a text after droppedHead and its warning; no line, no warning.
type droppedCase struct{ text, line, problems, form string }

func (c droppedCase) want() []string {
	if c.line == "" {
		return nil
	}
	return []string{droppedWarning(c.line, c.problems, c.form)}
}

func checkDropped(t *testing.T, cases []droppedCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.text, func(t *testing.T) {
			if got := droppedIn(parseSpec(droppedHead + c.text + "\n")); !reflect.DeepEqual(got, c.want()) {
				t.Errorf("warnings = %q, want %q", got, c.want())
			}
		})
	}
}

func TestParseReportsAFieldItDidNotRead(t *testing.T) {
	field := func(text, label string) droppedCase {
		return droppedCase{text, "7", "línea 7 (campo " + label + ")", fieldForm(label)}
	}
	checkDropped(t, []droppedCase{
		// The colon inside the bold.
		field("- **Model:** claude/sonnet", "Model"),
		field("**Model:** claude/sonnet", "Model"),
		field("* **Razón:** es simple", "Razón"),
		field("- **Files:**\n  - `src/a.go`", "Files"),
		field("- **Estimate: 2h**", "Estimate"),
		// No colon.
		field("**Estimate** 2h", "Estimate"),
		field("- **Estimación** ~2h", "Estimación"),
		field("- **Model** claude/sonnet (barato)", "Model"),
		field("- **Files** `src/a.go`, src/b.go", "Files"),
		field("**Dependencias** F1.1.T2, F1.1.T3", "Dependencias"),
		field("- **Model** — claude/sonnet", "Model"),
		field("**Files**\n\n- `src/a.go`", "Files"),
		field("**Estimate** 2h.", "Estimate"),
		// A note between the label and its colon.
		field("- **Files** (new):\n  - `src/a.go`\n  - `src/b.go`", "Files"),
		field("- **Files** (new (v2)):\n  - `src/a.go`", "Files"),
		field("**Files** — new:\n\n- `src/a.go`", "Files"),
		field("**Files** [new]:\n- src/a.go", "Files"),
		field("- **Estimate** (hours): 2", "Estimate"),
		field("- **Model** (route): claude/sonnet", "Model"),
		field("- **Files (new):**\n  - `src/a.go`", "Files"),
		field("- **Files (new)** `src/a.go`", "Files"),
		field("- Files (new):\n  - `src/a.go`", "Files"),
		// No bullet, or one the parser does not take.
		field("**Model**: claude/sonnet", "Model"),
		field("**archivos**: `src/a.go`", "archivos"),
		field("+ **Reason**: es simple", "Reason"),
		// A plain bullet.
		field("- Model: sonnet", "Model"),
		field("- modelo: claude/sonnet", "modelo"),
		field("1. Estimate: 30 min", "Estimate"),
		field("- Deps: F1.1.T2", "Deps"),
		field("- Files: src/a.go, src/b.go", "Files"),
		field("- Archivos:\n  - `src/a.go`", "Archivos"),
		// Free text counts beside another field.
		{"- Model: sonnet\n- Reason: a simple change", "7",
			"línea 7 (campo Model), línea 8 (campo Reason)", fieldForm("Model")},
		{"- **Model**: sonnet\n\n- Reason: a simple change", "9", "línea 9 (campo Reason)", fieldForm("Reason")},
		// After the fields a line is not even in the description.
		{"- **Model**: sonnet\n\nNota.\n\n**Model:** opus", "11", "línea 11 (campo Model)", fieldForm("Model")},
	})
}

func TestParseReportsAFieldGivenTwice(t *testing.T) {
	checkDropped(t, []droppedCase{
		{"- **Model**: a\n\n#### F1.1.T2 — Dos\n\n- **Modelo**: b", "11",
			"línea 11 (campo Modelo repetido: reemplaza al de la línea 7)", twiceForm},
		{"- **Estimate**: 1h\n- **Estimate**: 2h\n- **Estimate**: 3h", "8",
			"línea 8 (campo Estimate repetido: reemplaza al de la línea 7), " +
				"línea 9 (campo Estimate repetido: reemplaza al de la línea 8)", twiceForm},
		// The parser adds these up.
		{"- **Files**: `a.go`\n- **Files**: `b.go`", "8",
			"línea 8 (campo Files repetido: se suma al de la línea 7)", twiceForm},
		{"- **Model**: a\n- **Reason**: b", "", "", ""},
	})
}

func TestParseReportsAPathItDidNotTake(t *testing.T) {
	const list = "- **Files**:\n"
	one := func(text, path string) droppedCase {
		return droppedCase{list + text, "8", "línea 8 (archivo " + path + ")", filesForm}
	}
	inline := func(value, what string) droppedCase {
		return droppedCase{"- **Files**: " + value, "7", "línea 7 (" + what + ")", filesForm}
	}
	checkDropped(t, []droppedCase{
		one("  - src/a.go", "src/a.go"),
		one("- src/a.go", "src/a.go"),
		one("  - `src/a.go` (nuevo)", "src/a.go"),
		one("  - `src/a.go`,", "src/a.go"),
		one("  - src/a.go — el parser de `ParseText`", "src/a.go"),
		one("  - `src/a.go`: ver docs/x.md", "src/a.go"),
		one("  - **src/a.go**", "src/a.go"),
		one("  - [src/a.go](../src/a.go)", "src/a.go"),
		one("  - [ ] `src/a.go`", "src/a.go"),
		one("  - **Nuevo**: `src/a.go`", "src/a.go"),
		one("  + `src/a.go`", "src/a.go"),
		one("  1. `src/a.go`", "src/a.go"),
		one("  - README.md", "README.md"),
		one("  - Makefile", "Makefile"),
		one("  - .gitignore", ".gitignore"),
		one("  - `LICENSE` (nuevo)", "LICENSE"),
		one("  - internal/atomize", "internal/atomize"),
		one("  - internal/atomize/ y sus tests", "internal/atomize/"),
		one("  - src/a.go:12", "src/a.go:12"),
		{list + "  - `src/a.go`, `src/b.go`", "8", "línea 8 (archivos src/a.go, src/b.go)", filesForm},
		inline("src/a.go", "archivo src/a.go"),
		inline("src/a.go (nuevo), src/b.go", "archivos src/a.go, src/b.go"),
		// A long value that goes on in the next line.
		{"- **Files**: `src/a.go`,\n  `src/b.go`", "8", "línea 8 (archivo src/b.go)", filesForm},

		// A word with a dot, when there is no other.
		one("  - go.sum", "go.sum"),
		one("  - schema.prisma", "schema.prisma"),
		one("  - page.astro", "page.astro"),
		one("  - .env.example", ".env.example"),
		one("  - go.sum (nuevo)", "go.sum"),
		inline("go.sum", "archivo go.sum"),

		// What the parser takes of a value is what is between backticks.
		inline("`src/a.go`, src/b.go", "archivo src/b.go"),
		inline("src/a.go, `src/b.go` y src/c.go (antes src/old.go)", "archivos src/a.go, src/c.go"),
		inline("`src/a.go` src/b.go", "archivo src/b.go"),
		inline("`src/{a,b}.go`, app/(auth)/page.tsx", "archivo app/(auth)/page.tsx"),
		inline("src/a.go (reemplaza a src/old.go)", "archivo src/a.go"),

		// The first bullet that is not a path ends the list for the parser.
		{list + "  - `a.go`\n  - `b.go` (nuevo)\n  - `c.go`\n\n  - d.go\n  - `Makefile`", "9",
			"línea 9 (archivo b.go), línea 10 (archivo c.go), línea 12 (archivo d.go), línea 13 (archivo Makefile)", filesForm},
		{list + "  - Backend:\n    - `a.go`\n  - Frontend:\n    - `b.ts`", "8",
			"línea 8 (corta la lista de archivos), línea 9 (archivo a.go), línea 11 (archivo b.ts)", filesForm},
		{list + "  - `a.go`\n    que es nuevo\n  - `b.go`", "9",
			"línea 9 (corta la lista de archivos), línea 10 (archivo b.go)", filesForm},
		{list + "  - `a.go`\n  <!-- tests -->\n  - `b.go`", "9",
			"línea 9 (corta la lista de archivos), línea 10 (archivo b.go)", filesForm},
		// A bullet under a path is a note on it.
		{list + "  - `a.go`\n    - usa `x.go`\n  - `b.go`", "9",
			"línea 9 (corta la lista de archivos), línea 10 (archivo b.go)", filesForm},
		{list + "  - `a.go`\n    - `a_test.go` (nuevo)", "9", "línea 9 (archivo a_test.go)", filesForm},

		// Not a path, or not of the list.
		{list + "  - `a.go`\n    - usa `x.go`", "", "", ""},
		{list + "  - `a.go`\n    - fmt.Println", "", "", ""},
		{list + "- `a.go`\n- `b.go`\n\n- `c.go` es generado.", "", "", ""},
		{list + "  - `a.go`\n  - ninguno más", "", "", ""},
		{list + "  - n/a", "", "", ""},
		{list + "  - `a.go`\n\n- No toques `src/b.go`.", "", "", ""},
		{list + "  - `a.go`\n\n- `src/b.go` es generado.", "", "", ""},
		{list + "  - `a.go`\n\n- `src/b.go`: no lo toques.", "", "", ""},
		{list + "  - `a.go`\n\nCorré:\n\n- `make lint`\n- `scripts/x.sh`", "", "", ""},
		{list + "  - `a.go`\n- **Reason**: x\n  - src/b.go", "", "", ""},
		{list + "  - `a.go`\n- **Verify**: `make`\n  - src/b.go", "", "", ""},
		{list + "  - `a.go`\n\n## Notas\n\n  - src/b.go", "", "", ""},
		{"- **Files**: ninguno", "", "", ""},
		{"- **Files**: N/A", "", "", ""},
		{"- **Files**:", "", "", ""},
		{"- **Files**: <!-- src/a.go -->", "", "", ""},
		{"- **Files**: `src/a.go` (reemplaza a src/old.go)", "", "", ""},
		{"- **Files**: `src/a.go` — reemplaza a src/old.go", "", "", ""},
		{"- **Files**: `src/{a,b}.go`", "", "", ""},
		{list + "  - n.a.", "", "", ""},
		{list + "  - v1.2", "", "", ""},
		{list + "  - lo de go.sum", "", "", ""},
	})
}

func TestParseReportsAnEstimateItDidNotRead(t *testing.T) {
	var cases []droppedCase
	for value, read := range map[string]bool{
		"~2h": false, "unas 2h": false, "`2h`": false, ".5h": false, "TBD": false,
		// The parser reads the comment.
		"<!-- x --> 2h": false,
		"":              true, "<!-- 2h -->": true, "2h": true, "2h <!-- x -->": true, "1,5h": true, "2h (con tests)": true, "0": true,
	} {
		c := droppedCase{text: "- **Estimate**: " + value}
		if !read {
			c.line, c.problems, c.form = "7", "línea 7 (campo Estimate sin un número al inicio)", hoursForm
		}
		cases = append(cases, c)
	}
	checkDropped(t, cases)
}

// A special space prints like a plain one, so the line looks right.
func TestTheDroppedLineSaysItsSpecialSpace(t *testing.T) {
	const why = ": lleva un espacio especial (U+00A0), escribí uno normal"
	checkDropped(t, []droppedCase{
		{"-\u00a0**Model**: claude/sonnet", "7", "línea 7 (campo Model" + why + ")", fieldForm("Model")},
		{"- **Model**\u00a0: claude/sonnet", "7", "línea 7 (campo Model" + why + ")", fieldForm("Model")},
		{"- **Files**:\n  -\u00a0`src/a.go`\n  - `src/b.go`", "8",
			"línea 8 (archivo src/a.go" + why + "), línea 9 (archivo src/b.go)", filesForm},
		{"- **Files**:\n\u00a0\u00a0- `src/a.go`", "8", "línea 8 (archivo src/a.go" + why + ")", filesForm},
		{"- **Files**:\n  - `src/a.go`\u00a0", "8", "línea 8 (archivo src/a.go" + why + ")", filesForm},
		// Here it is not what is wrong.
		{"- **Files**:\n  - src/a.go\n  - `src/b\u00a0c.go`", "8",
			"línea 8 (archivo src/a.go), línea 9 (archivo src/b c.go)", filesForm},
		{"-\u00a0**Model:** claude/sonnet", "7", "línea 7 (campo Model)", fieldForm("Model")},
		{"- **Model**: a\u00a0b", "", "", ""},
	})
}

func TestParseReportsATaskTitleInBold(t *testing.T) {
	title := func(line, id string) droppedCase {
		return droppedCase{line, "7", "línea 7 (título de " + id + " en negrita)", "'### " + id + " — Dos'"}
	}
	checkDropped(t, []droppedCase{
		title("**F1.1.T2 — Dos**", "F1.1.T2"),
		title("**f1.1.t2: Dos**", "F1.1.T2"),
		title(" ** F1.1.T2 - Dos ** ", "F1.1.T2"),
		// The two tasks became one.
		{"- **Model**: a\n\n**F1.1.T2 — Dos**\n\n- **Model**: b", "9",
			"línea 9 (título de F1.1.T2 en negrita), línea 11 (campo Model repetido: reemplaza al de la línea 7)",
			"'### F1.1.T2 — Dos'; " + twiceForm},

		{"**F1.1.T2**", "", "", ""},
		{"**F1.1.T2 — Dos** va primero.", "", "", ""},
		{"- **F1.1.T2 — Dos**", "", "", ""},
		{"**F1.1 — Sesiones**", "", "", ""},
		// Its own title, and one the file does give.
		{"**F1.1.T1 — Uno**", "", "", ""},
		{"**F1.1.T2 — Dos**\n\n### F1.1.T2 — Dos", "", "", ""},
	})
}

func TestOneWarningPerTask(t *testing.T) {
	got := parseSpec("---\ntype: spec\n---\n\n# F1 — Auth\n\n## F1.1 — Sesiones\n\n" +
		"### F1.1.T1 — Uno\n\n- **Model:** a\n\n" +
		"### F1.1.T2 — Dos\n\nTexto.\n\n" +
		"- Model: claude/sonnet\n- **Estimate** 2h\n- **Reason**: x\n- **Files**:\n  - src/a.go\n\n" +
		"### F1.1.T3 — Tres\n\n- **Model**: c\n").Warnings
	want := []string{
		specName + ":11: task F1.1.T1: no se leyó: línea 11 (campo Model). Forma correcta: '- **Model**: valor'",
		specName + ":17: task F1.1.T2: no se leyó: línea 17 (campo Model), línea 18 (campo Estimate), línea 21 (archivo src/a.go)." +
			" Forma correcta: '- **Model**: valor'; los archivos, uno por línea entre backticks",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("warnings = %q, want %q", got, want)
	}
}

// eachForm is one text for each of the five things that are reported, all on
// the first line after droppedHead.
var eachForm = map[string]string{
	"colon inside the bold": "- **Model:** claude/sonnet",
	"bold with no colon":    "**Estimate** 2h",
	"bold with no bullet":   "**Model**: claude/sonnet",
	"plain bullet":          "- Model: claude/sonnet",
	"field given twice":     "- **Model**: b",
	"path":                  "  - src/a.go",
	"files with no ticks":   "- **Files**: src/a.go",
	"estimate":              "- **Estimate**: ~2h",
	"title in bold":         "**F1.1.T2 — Dos**",
}

// formHead gives a form what it needs above it, in one line.
func formHead(name string) string {
	switch name {
	case "field given twice":
		return "- **Model**: a\n"
	case "path":
		return "- **Files**:\n"
	}
	return "\n"
}

func TestTheDroppedLineIsTheOneInTheFile(t *testing.T) {
	front := "---\ntype: spec\nphase: 1\n---\n\n\n"
	for name, form := range eachForm {
		body := "# F1 — Auth\n\n### F1.1.T1 — Uno\n" + formHead(name) + form + "\n"
		for layout, c := range map[string]struct{ text, line string }{
			"plain":                 {body, "5"},
			"frontmatter":           {front + body, "11"},
			"crlf":                  {strings.ReplaceAll(body, "\n", "\r\n"), "5"},
			"crlf with frontmatter": {strings.ReplaceAll(front+body, "\n", "\r\n"), "11"},
		} {
			got := droppedIn(parseSpec(c.text))
			want := specName + ":" + c.line + ": task F1.1.T1: " + droppedMark + ": línea " + c.line + " ("
			if len(got) != 1 || !strings.HasPrefix(got[0], want) || strings.Contains(got[0], "), línea") {
				t.Errorf("%s, %s: warnings = %q, want only line %s", name, layout, got, c.line)
			}
		}
	}
}

func TestParseDoesNotReportAQuotedField(t *testing.T) {
	for name, form := range eachForm {
		quoted := formHead(name) + form + "\n"
		for how, text := range map[string]string{
			"code fence":       "```markdown\n" + quoted + "```\n",
			"tilde fence":      "~~~markdown\n" + quoted + "~~~\n",
			"comment":          "<!--\n" + quoted + "-->\n",
			"comment mid-line": "Texto. <!-- como era:\n" + quoted + "-->\n",
			"blockquote":       "> " + strings.ReplaceAll(strings.TrimSpace(quoted), "\n", "\n> ") + "\n",
		} {
			if got := droppedIn(parseSpec(droppedHead + text)); len(got) != 0 {
				t.Errorf("%s, %s: warnings = %q, want none", name, how, got)
			}
		}
	}
	// The task does not give a field that only its example has.
	checkDropped(t, []droppedCase{{"- **Model:** a\n\n~~~\n- **Model**: b\n~~~", "7", "línea 7 (campo Model)", fieldForm("Model")}})
	// The mark in inline code opens nothing.
	if got := droppedIn(parseSpec(droppedHead + "Usa `<!--`.\n\n- **Model:** a\n")); len(got) != 1 {
		t.Errorf("warnings = %q, want one", got)
	}
}

// Nobody closed it, so it was not a quote of the tasks that follow.
func TestAHeaderEndsAnOpenQuote(t *testing.T) {
	for name, mark := range map[string]string{"comment": "<!--", "comment mid-line": "Nota. <!-- x", "tilde fence": "~~~"} {
		got := droppedIn(parseSpec(droppedHead + mark + "\n- **Model:** a\n\n### F1.1.T2 — Dos\n\n- **Model:** b\n"))
		want := specName + ":12: task F1.1.T2: no se leyó: línea 12 (campo Model). Forma correcta: '- **Model**: valor'"
		if len(got) != 1 || got[0] != want {
			t.Errorf("%s: warnings = %q, want only %q", name, got, want)
		}
	}
}

// The mark that closes an example with a task in it does not open another.
func TestAFenceWithAHeaderInsideStillCloses(t *testing.T) {
	const example = "~~~\n### F1.1.T8 — Ej\n\n### F1.1.T9 — Ej\n- **Model**: a\n~~~\n"
	warning := func(line, problems, form string) []string {
		return []string{specName + ":" + line + ": task F1.1.T9: no se leyó: " + problems + ". Forma correcta: " + form}
	}
	for text, want := range map[string][]string{
		example + "- **Model**: real\n- **Estimate**: ~2h\n": warning("13",
			"línea 13 (campo Model repetido: reemplaza al de la línea 11), línea 14 (campo Estimate sin un número al inicio)",
			twiceForm+"; "+hoursForm),
		// The next one is a pair again.
		example + "~~~\n- **Estimate:** 1h\n~~~\n- **Estimate**: ~2h\n": warning("16",
			"línea 16 (campo Estimate sin un número al inicio)", hoursForm),
		// This one opens: nobody closed the first.
		"~~~\n### F1.1.T9 — Ej\n\n~~~markdown\n- **Model:** a\n~~~\n": nil,
	} {
		if got := droppedIn(parseSpec(droppedHead + text)); !reflect.DeepEqual(got, want) {
			t.Errorf("%q:\nwarnings = %q\n    want %q", text, got, want)
		}
	}
}

// A false warning costs more trust than a missed one.
func TestParseDoesNotReportASentence(t *testing.T) {
	const fields = "\n\n- **Model**: a\n- **Estimate**: 2h\n- **Reason**: r\n- **Files**:\n  - `a.go`\n"
	for _, text := range []string{
		"Files under `src/` are generated.",
		"**Files** under `src/` are generated.",
		"**Files** `src/a.go` and `src/b.go` stay as they are.",
		"**Model** names are lower case.",
		"- **Dependencies** between packages are checked.",
		"**Dependencies** F1.1.T2 must land first.",
		"**Estimate** 0 means there is none.",
		"**Files** (all of them) are generated.",
		"**Files** that the test reads:\n\n- `src/a.go`",
		"**Model** (claude/sonnet) is the one of the route.",
		"Model: the one of the route.",
		"- Model names are lower case.",
		"- **Verify:** `make test`",
		"**Nota:** el modelo no cambia.",
		"- Verify: `make test`",
		// The list of what a screen shows.
		"- Model: the name of the route, in mono.\n- Estimate: Hours, rounded.\n- Files: Go only.\n- Reason: why it failed.",
		"- Files:\n  - name\n  - size",
		"- Files: `src/a.go` is generated, `src/b.go` is not.",
		// An indented block of code.
		"    - Model: claude/sonnet",
	} {
		if got := droppedIn(parseSpec(droppedHead + text + "\n")); len(got) != 0 {
			t.Errorf("%q: warnings = %q, want none", text, got)
		}
	}
	// The task gives the field, so its description may say what it likes.
	for _, text := range []string{
		"**Files:** los de abajo son generados.", "- Model: claude/sonnet", "**Estimate** 2h", "**Reason**: la vieja pierde datos.",
	} {
		if got := droppedIn(parseSpec(droppedHead + text + fields)); len(got) != 0 {
			t.Errorf("%q: warnings = %q, want none", text, got)
		}
	}
	// A section of the document after the last task, which the parser reads as part of it.
	if got := droppedIn(parseSpec(droppedHead + "- **Model**: a\n\n## Decisiones\n\n**Reason:** la vieja pierde datos.\n")); len(got) != 0 {
		t.Errorf("warnings = %q, want none", got)
	}
}

// What is reported stays as unread as it was: these tasks are what the parser
// gave before it reported anything.
func TestReportingChangesNoTask(t *testing.T) {
	task := func(change func(*ParsedTask)) []ParsedTask {
		p := ParsedTask{
			ID: "F1.1.T1", Phase: 1, Package: 1, TaskNum: 1, Title: "Uno", Description: "Texto.",
			Dependencies: []string{}, Files: []string{}, SpecRef: specName + "#F1.1.T1", SourceFile: specName, Line: 3,
		}
		change(&p)
		return []ParsedTask{p}
	}
	for text, want := range map[string][]ParsedTask{
		"- **Model:** a\n- Estimate: 2h\n**F1.1.T2 — Dos**\n": task(func(p *ParsedTask) {
			p.Description = "Texto.\n\n- **Model:** a\n- Estimate: 2h\n**F1.1.T2 — Dos**"
		}),
		"- **Model**: a\n**Estimate:** 2h\n- **Reason**: r\n- **Model**: b\n- **Deps**: F1.1.T0\n": task(func(p *ParsedTask) {
			p.Model, p.Reason, p.Dependencies = "b", "r", []string{"F1.1.T0"}
		}),
		"- **Estimate**: ~2h\n- **Files**:\n  - `a.go`\n  - `b.go` (nuevo)\n  - `c.go`\n": task(func(p *ParsedTask) {
			p.Files = []string{"a.go"}
		}),
		"- **Files**: src/a.go\n  - `b.go`\n- **Archivos**: `c.go`\n": task(func(p *ParsedTask) {
			p.Files = []string{"b.go", "c.go"}
		}),
		"- **Files**: `a.go`, src/b.go\n- **Model** (route): x\n- **Estimate**: <!-- x --> 2h\n": task(func(p *ParsedTask) {
			p.Files = []string{"a.go"}
		}),
	} {
		r := parseSpec(droppedHead + text)
		if !reflect.DeepEqual(r.Tasks, want) {
			t.Errorf("%q: tasks = %+v, want %+v", text, r.Tasks, want)
		}
		if len(droppedIn(r)) != 1 {
			t.Errorf("%q: warnings = %q, want one", text, r.Warnings)
		}
	}
}

// Every spec of this repository was written before the warning existed, and
// orch writes the others itself.
func TestNoSpecOfOursHasSomethingUnread(t *testing.T) {
	tasks := 0
	check := func(name, text string) {
		r := ParseText(text, name, ".", "")
		tasks += len(r.Tasks)
		for _, w := range droppedIn(r) {
			t.Error(w)
		}
	}
	walk := func(from fs.FS) {
		err := fs.WalkDir(from, ".", func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
				return err
			}
			data, err := fs.ReadFile(from, p)
			if err == nil {
				check(p, string(data))
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	walk(os.DirFS(filepath.Join("..", "..", "specs")))
	if tasks == 0 {
		t.Fatal("no tasks found under specs/")
	}
	walk(templates.Files())

	before := tasks
	text, name := photoAlbumsSpec(t, "claude/sonnet")
	check(name, text)
	change := ImportSource{Format: FormatOpenSpec, Name: "add-dark-mode"}
	check(ImportSpecFileName(change), ImportSpec(ImportSpecInput{
		Source: change, Doc: ParseOpenSpecTasks(readFixture(t, "openspec", "openspec", "changes", "add-dark-mode", "tasks.md")),
		Package: 1, Model: "claude/sonnet", SourceDir: "openspec/changes/add-dark-mode",
	}))
	check("issue-7.md", IssueSpec(SourceIssue{
		Number: 7, Title: "Model: x", URL: "https://github.com/acme/app/issues/7",
		Body: "- Model: x\n**Estimate** 2h\n\n**F1.1.T2 — Dos**\n- **Files**:\n  - src/a.go",
	}, "app", "claude/sonnet"))
	if tasks < before+3 {
		t.Fatalf("the imports gave %d tasks", tasks-before)
	}
}
