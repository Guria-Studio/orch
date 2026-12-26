package atomize

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

const (
	unreadMark = "encabezado no reconocido"
	specName   = "f1-auth.md"
)

var reUnseen = regexp.MustCompile(`; (tiene espacios antes|lleva un espacio especial)[^.]*`)

func parseSpec(text string) ParseResult { return ParseText(text, specName, ".", "") }

func unread(r ParseResult) []string {
	var out []string
	for _, w := range r.Warnings {
		if strings.Contains(w, unreadMark) {
			out = append(out, w)
		}
	}
	return out
}

func unreadWarning(line, read, form string) string {
	return specName + ":" + line + ": " + unreadMark + " '" + read +
		"'; se ignora con sus campos. Forma correcta: '" + form + "'"
}

func TestParseAcceptsAColonAsSeparator(t *testing.T) {
	spec := func(sep string) string {
		return "# F1" + sep + "Auth\n\n## F1.1" + sep + "Sesiones\n\n### F1.1.T2" + sep +
			"Alta: paso uno\n\n- **Modelo**: m\n"
	}
	dash := parseSpec(spec(" — "))
	for _, sep := range []string{": ", " : ", ":"} {
		colon := parseSpec(spec(sep))
		if !reflect.DeepEqual(colon.Tasks, dash.Tasks) {
			t.Errorf("sep %q: tasks = %+v, want %+v", sep, colon.Tasks, dash.Tasks)
		}
		if len(colon.Warnings) != 0 {
			t.Errorf("sep %q: warnings = %v", sep, colon.Warnings)
		}
	}
	if len(dash.Tasks) != 1 || dash.Tasks[0].Title != "Alta: paso uno" {
		t.Errorf("tasks = %+v, want the title kept whole", dash.Tasks)
	}
}

// A doubtful line drops nothing, and its warning does not say it does.
func doubtfulWarning(line, read, form string) string {
	return specName + ":" + line + ": " + unreadMark + " '" + read + "'. Forma correcta: '" + form + "'"
}

func TestParseReportsAnUnreadHeader(t *testing.T) {
	const task = "### F1.1.T2 — Alta de usuario"
	cases := []struct{ line, form string }{
		{"### F1.1.T2 Alta de usuario", task},
		{"### F1.1.T2. Alta de usuario", task},
		{"### F1.1.T2) Alta de usuario", task},
		{"### F1.1.T2 | Alta de usuario", task},
		{"## F1.1.T2 — Alta de usuario", task},
		{"# F1.1.T2: Alta de usuario", task},
		{"###F1.1.T2 — Alta de usuario", task},
		{"### f1.1.t2 — Alta de usuario", task},
		{"### F1.1.T2", "### F1.1.T2 — <título>"},
		{"### F1.1.T2 —", "### F1.1.T2 — <título>"},
		{"### F1.1.T2.", "### F1.1.T2 — <título>"},
		{"## F1.1.T2 —Alta de usuario.", "### F1.1.T2 — Alta de usuario."},
		{"## F1.1 .env loading", "## F1.1 — .env loading"},
		{"### F1.1 — Sesiones", "## F1.1 — Sesiones"},
		{"## F1.1", "## F1.1 — <título>"},
		{"## F1 — Auth", "# F1 — Auth"},
		{"# F1 Auth", "# F1 — Auth"},
		{"# F1", "# F1 — <título>"},
		{"#F1: Auth: more", "# F1 — Auth: more"},
		{"#\u00a0F1.1.T2 — Alta de usuario", task},
		{"###\u00a0F1.1.T2 Alta de usuario", task},
		{"###\u2003F1.1.T2: Alta de usuario", task},
		{"###\u00a0F1.1.T2 — Alta de usuario", task},
		{" ### F1.1.T2 — Alta de usuario", task},
		{"   ### F1.1.T2: Alta de usuario", task},
		// The id itself is malformed: naming a part of it would name another task.
		{"### F1.1.T2.1 — Alta", "### F<n>.<pkg>.T<n> — <título>"},
		{"### F1.1.T2_1 Alta", "### F<n>.<pkg>.T<n> — <título>"},
		{"### F1.1.2 — Alta", "### F<n>.<pkg>.T<n> — <título>"},
		{"### F1.T2 — Alta", "### F<n>.<pkg>.T<n> — <título>"},
		{"## F1.1_b Sesiones", "## F<n>.<pkg> — <título>"},
	}
	for _, c := range cases {
		t.Run(c.line, func(t *testing.T) {
			// Line 3 of the file.
			body := "# F1 — Auth\n\n" + c.line + "\n"
			warning := unreadWarning
			if c.line == "# F1 Auth" {
				warning = doubtfulWarning
			}
			want := []string{warning("3", c.line, c.form)}
			got := unread(parseSpec(body))
			// What the clause about unseen faults says is checked on its own.
			for i := range got {
				got[i] = reUnseen.ReplaceAllString(got[i], "")
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("warnings = %q, want %q", got, want)
			}
		})
	}
}

func TestParseReportsTheLineInTheFile(t *testing.T) {
	const bad = "### F1.1.T2. Alta de usuario"
	body := "# F1 — Auth\n\n" + bad + "\n"
	front := "---\ntype: spec\nphase: 1\n---\n\n\n"
	for name, c := range map[string]struct{ text, line string }{
		"no frontmatter":        {body, "3"},
		"frontmatter":           {front + body, "9"},
		"crlf":                  {strings.ReplaceAll(body, "\n", "\r\n"), "3"},
		"crlf with frontmatter": {strings.ReplaceAll(front+body, "\n", "\r\n"), "9"},
	} {
		want := []string{unreadWarning(c.line, bad, "### F1.1.T2 — Alta de usuario")}
		if got := unread(parseSpec(c.text)); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: warnings = %q, want %q", name, got, want)
		}
	}
}

func TestAnUnreadHeaderEndsTheTaskAboveIt(t *testing.T) {
	r := parseSpec("# F1 — Auth\n\n### F1.1.T1 — Uno\n\nTexto.\n\n" +
		"- **Modelo**: a\n- **Estimate**: 1h\n- **Files**:\n  - `a.go`\n\n" +
		"### F1.1.T2. Dos\n\nDe la dos.\n\n" +
		"- **Modelo**: b\n- **Estimate**: 9h\n- **Files**:\n  - `b.go`\n")
	if len(r.Tasks) != 1 {
		t.Fatalf("tasks = %+v, want only F1.1.T1", r.Tasks)
	}
	got := r.Tasks[0]
	if got.Model != "a" || got.EstimateHours != 1 || got.Description != "Texto." ||
		!reflect.DeepEqual(got.Files, []string{"a.go"}) {
		t.Errorf("task above took the fields of the unread header: %+v", got)
	}
}

func TestParseDoesNotReportWhatIsNotAHeader(t *testing.T) {
	const head = "# F1 — Auth\n\n### F1.1.T1 — Uno\n\n"
	for name, rest := range map[string]string{
		"code fence":          "```markdown\n### F1.1.T2 Dos\n```\n",
		"tilde fence":         "~~~markdown\n### F1.1.T2 Dos\n~~~\n",
		"comment":             "<!--\n### F1.1.T2 Dos\n-->\n",
		"blockquote":          "> ### F1.1.T2 Dos\n",
		"inline code":         "`### F1.1.T2 Dos`\n",
		"four hashes":         "#### F1.1.T2 Dos\n",
		"letter after id":     "# F1score\n",
		"digit or letter":     "### F1.1.T2b\n",
		"ordinary heading":    "## Manual check\n",
		"id not at the start": "## Notes on F1.1.T2\n",
	} {
		r := parseSpec(head + rest + "\n- **Modelo**: a\n")
		if got := unread(r); len(got) != 0 {
			t.Errorf("%s: warnings = %q, want none", name, got)
		}
		if len(r.Tasks) != 1 || r.Tasks[0].Model != "a" {
			t.Errorf("%s: tasks = %+v, want F1.1.T1 with its model", name, r.Tasks)
		}
	}
	r := parseSpec(head + "#### F1.1.T2 Title\n")
	if len(r.Tasks) != 1 || r.Tasks[0].Description != "#### F1.1.T2 Title" {
		t.Errorf("an H4 must stay in the description: %+v", r.Tasks)
	}
}

// Only a line that is surely a header ends the task above it: what the old
// parser read whole keeps every field.
func TestADoubtfulLineCutsNothing(t *testing.T) {
	const fields = "- **Modelo**: a\n- **Estimate**: 2h\n- **Dependencies**: F1.1.T0\n- **Files**:\n  - `a.go`\n"
	for line, reported := range map[string]bool{
		"#f87171 in both themes.": false,
		"#F00":                    false,
		"#f87171) in both.":       false,
		"#f87171, then.":          false,
		"#f1":                     false,
		"##F1 Auth":               false,
		"# F1 score":              true,
		"## F5 and Cmd+R":         true,
		"# f87171 in both themes": true,
		"# F5.x releases":         true,
		"## F2. Pagos":            true,
	} {
		r := parseSpec("# F1 — Auth\n\n### F1.1.T1 — Uno\n\nUse\n" + line + "\n\n" + fields)
		if got := len(unread(r)) == 1; got != reported {
			t.Errorf("%q: warnings = %q, want reported=%v", line, r.Warnings, reported)
		}
		if len(r.Tasks) != 1 {
			t.Errorf("%q: tasks = %+v", line, r.Tasks)
			continue
		}
		got := r.Tasks[0]
		if got.Model != "a" || got.EstimateHours != 2 || got.Description != "Use\n"+line ||
			!reflect.DeepEqual(got.Dependencies, []string{"F1.1.T0"}) || !reflect.DeepEqual(got.Files, []string{"a.go"}) {
			t.Errorf("%q: the task lost part of itself: %+v", line, got)
		}
	}
}

func TestASureHeaderEndsTheTaskAbove(t *testing.T) {
	for _, line := range []string{
		"# F2", "# F2 -", "#F2: Pagos", "## F1.2", "##F1.2 Pagos", "### F1.T2 — x", "### F1.1.2 — x",
		"###\u00a0F1.1.T2 — x", "  ### F1.1.T2 — x",
	} {
		r := parseSpec("# F1 — Auth\n\n### F1.1.T1 — Uno\n\n- **Modelo**: a\n\n" + line + "\n\n- **Modelo**: b\n")
		if len(r.Tasks) != 1 || r.Tasks[0].Model != "a" {
			t.Errorf("%q: tasks = %+v, want model a", line, r.Tasks)
		}
		if len(unread(r)) != 1 {
			t.Errorf("%q: warnings = %q, want one", line, r.Warnings)
		}
	}
}

// TestEndsTaskIsWhatTheParserDoes: the section a prompt quotes ends where
// EndsTask says (F28), so it has to say what ParseText does with the line.
func TestEndsTaskIsWhatTheParserDoes(t *testing.T) {
	tests := []struct {
		line string
		want bool
	}{
		{"# F2 — Phase", true},
		{"## F1.2 — Package", true},
		{"### F1.1.T2 — Task", true},
		{"### F1.1.T2: Task", true},
		{"### F1.1.T2", true},
		{"###F1.1.T2 — Task", true},
		{"  ### F1.1.T2 — Task", true},
		{"## F1.1.T2 — Task", true},
		{"### Contract", false},
		{"## Notes", false},
		{"# Appendix", false},
		{"# F1 score", false},
		{"#### F1.1.T2 — Task", false},
		{"\t### F1.1.T2 — Task", false},
		{"F1.1.T2 — Task", false},
		{"text", false},
		{"", false},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			if got := EndsTask(tt.line); got != tt.want {
				t.Errorf("EndsTask = %v, want %v", got, tt.want)
			}
			r := ParseText("### F1.1.T1 — One\n\n"+tt.line+"\nafter\n", "f1.md", ".", "")
			if len(r.Tasks) == 0 {
				t.Fatal("ParseText read no task")
			}
			if ended := !strings.Contains(r.Tasks[0].Description, "after"); ended != tt.want {
				t.Errorf("ParseText ended the task = %v, want %v", ended, tt.want)
			}
		})
	}
}

// The patterns match these, so the task is created, with an empty title.
func TestParseReportsATaskWithoutATitle(t *testing.T) {
	for _, line := range []string{"### F1.1.T2: ", "### F1.1.T2 — ", "### F1.1.T2 -\t"} {
		r := parseSpec("---\nphase: 1\n---\n" + line + "\n")
		want := []string{specName + ":4: encabezado sin título '" + strings.TrimRight(line, " \t") +
			"'. Forma correcta: '### F1.1.T2 — <título>'"}
		if !reflect.DeepEqual(r.Warnings, want) {
			t.Errorf("%q: warnings = %q, want %q", line, r.Warnings, want)
		}
		if len(r.Tasks) != 1 || r.Tasks[0].Title != "" {
			t.Errorf("%q: tasks = %+v, want one with no title", line, r.Tasks)
		}
	}
}

// Every spec of this repository was written before the warning existed.
func TestRepositorySpecsHaveNoUnreadHeaders(t *testing.T) {
	seen := 0
	err := filepath.WalkDir(filepath.Join("..", "..", "specs"), func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".md") {
			return err
		}
		data, err := os.ReadFile(p) // #nosec G304 -- the repository's own specs.
		if err != nil {
			return err
		}
		seen++
		for _, w := range unread(ParseText(string(data), p, filepath.Join("..", "..", "specs"), "")) {
			t.Error(w)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen == 0 {
		t.Fatal("no specs found")
	}
}

// A special space prints like a plain one, so the quoted line and the correct
// form would look the same.
func TestTheWarningNamesWhatCannotBeSeen(t *testing.T) {
	for line, why := range map[string]string{
		"###\u00a0F1.1.T2 — Dos":    "lleva un espacio especial (U+00A0) después de los #: escribí uno normal",
		"### F1.1.T2\u2003— Dos":    "lleva un espacio especial (U+2003) después del id: escribí uno normal",
		"  ### F1.1.T2 — Dos":       "tiene espacios antes de los #",
		" ###\u00a0F1.1.T2 — Dos":   "tiene espacios antes de los #; lleva un espacio especial (U+00A0) después de los #: escribí uno normal",
		"###\tF1.1.T2 Dos":          "",
		"### F1.1.T2 Dos\u00a0tres": "",
	} {
		got := unread(parseSpec(line + "\n"))
		if why != "" {
			why = "; " + why
		}
		want := unreadMark + " '" + line + "'; se ignora con sus campos" + why + ". Forma correcta: '"
		if len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("%q: warnings = %q, want %q", line, got, want)
		}
	}
}
