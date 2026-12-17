package cli

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// The CLIs orch can dispatch to are listed in `orch --help` and in each
// manual's "AI CLIs you need" section. model.Backends is the list
// (internal/providers checks every entry has an adapter); these tests fail
// when the help text or a manual names a different set, so adding a backend
// means adding it to the words people read, too.

func backendNames() []string {
	out := make([]string, 0, len(model.Backends))
	for _, b := range model.Backends {
		out = append(out, string(b))
	}
	return out
}

func TestHelpListsEveryBackend(t *testing.T) {
	root, _ := newRootCmd("test")
	long := strings.Join(strings.Fields(root.Long), " ")
	m := regexp.MustCompile(`route it to \(([^)]*)\)`).FindStringSubmatch(long)
	if m == nil {
		t.Fatalf("orch --help no longer says which CLIs a task can be routed to (\"route it to (...)\"):\n%s", root.Long)
	}
	var got []string
	for _, part := range regexp.MustCompile(`, | or `).Split(m[1], -1) {
		if part == "any ACP agent" {
			part = string(model.BackendACP)
		}
		got = append(got, part)
	}
	if want := backendNames(); !slices.Equal(got, want) {
		t.Errorf("orch --help lists %v; model.Backends is %v", got, want)
	}
}

func TestManualsListEveryBackend(t *testing.T) {
	sections := map[string]struct{ heading, count string }{
		"MANUAL.en.md": {"### AI CLIs you need", "all " + countWord["en"][len(model.Backends)]},
		"MANUAL.es.md": {"### CLIs de IA que necesitas", "las " + countWord["es"][len(model.Backends)]},
		"MANUAL.pt.md": {"### CLIs de IA que você precisa", "as " + countWord["pt"][len(model.Backends)]},
	}
	bullet := regexp.MustCompile("(?m)^- \\*\\*`([a-z]+)`\\*\\*")
	want := backendNames()
	slices.Sort(want)
	for name, s := range sections {
		raw, err := os.ReadFile(filepath.Join("..", "..", "docs", name)) // #nosec G304 -- a fixed path in the repo
		if err != nil {
			t.Fatal(err)
		}
		doc := string(raw)
		start := strings.Index(doc, s.heading)
		if start < 0 {
			t.Errorf("%s: no %q section", name, s.heading)
			continue
		}
		section := doc[start+len(s.heading):]
		if end := strings.Index(section, "\n#"); end >= 0 {
			section = section[:end]
		}
		var got []string
		for _, m := range bullet.FindAllStringSubmatch(section, -1) {
			got = append(got, m[1])
		}
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Errorf("%s %q lists %v; model.Backends is %v", name, s.heading, got, want)
		}
		if strings.HasSuffix(s.count, " ") || !strings.Contains(strings.Join(strings.Fields(section), " "), s.count) {
			t.Errorf("%s %q does not say %q (how many CLIs orch dispatches to)", name, s.heading, s.count)
		}
	}
}

// countWord spells the number of backends the way each manual writes it.
var countWord = map[string]map[int]string{
	"en": {6: "six", 7: "seven", 8: "eight", 9: "nine", 10: "ten"},
	"es": {6: "seis", 7: "siete", 8: "ocho", 9: "nueve", 10: "diez"},
	"pt": {6: "seis", 7: "sete", 8: "oito", 9: "nove", 10: "dez"},
}
