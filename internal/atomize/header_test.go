package atomize

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const (
	unreadMark = "encabezado no reconocido"
	specName   = "f1-auth.md"
)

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
		{"#f1", "# F1 — <título>"},
	}
	for _, c := range cases {
		t.Run(c.line, func(t *testing.T) {
			// Line 3 of the file.
			body := "# F1 — Auth\n\n" + c.line + "\n"
			want := []string{unreadWarning("3", c.line, c.form)}
			if got := unread(parseSpec(body)); !reflect.DeepEqual(got, want) {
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
