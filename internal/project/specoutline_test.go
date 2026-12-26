package project

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// A client reads "Campaña de lanzamiento › estrategia", not "Phase 6" or
// "F6.1". tasks.json names almost no phases; the specs name every phase
// (`# F6 — …`) and every package (`## F6.1 — Package: …`).
func TestSpecOutline(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, rel), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("specs/f6.md", "---\ntype: spec\n---\n\n# F6 — Campaña de lanzamiento\n\n## F6.1 — Package: estrategia\n\n### F6.1.T1 — x\n\n## F6.2 — Piezas\r\n")
	write("specs/f2.md", "# F2 - Cobros\n")

	tasks := []model.Task{
		{ID: "F6.1.T1", Phase: 6, SpecRef: "f6.md#F6.1.T1"},
		{ID: "F6.2.T1", Phase: 6, SpecRef: "specs/f6.md#F6.2.T1"}, // pre-bug-12 prefix
		{ID: "F2.1.T1", Phase: 2, SpecRef: "f2.md"},
		{ID: "F9.1.T1", Phase: 9, SpecRef: "missing.md"},
	}
	got, err := SpecOutline(root, "specs", tasks)
	if err != nil {
		t.Fatalf("SpecOutline: %v", err)
	}
	wantPhases := map[int]string{6: "Campaña de lanzamiento", 2: "Cobros"}
	for n, name := range wantPhases {
		if got.Phases[n] != name {
			t.Errorf("phase %d = %q, want %q", n, got.Phases[n], name)
		}
	}
	if _, ok := got.Phases[9]; ok {
		t.Error("a missing spec produced a phase title")
	}
	wantPackages := map[string]string{"6.1": "estrategia", "6.2": "Piezas"}
	for k, name := range wantPackages {
		if got.Packages[k] != name {
			t.Errorf("package %s = %q, want %q", k, got.Packages[k], name)
		}
	}
	if len(got.Packages) != len(wantPackages) {
		t.Errorf("packages = %v, want only %v (a task header is not a package)", got.Packages, wantPackages)
	}
}

// The parser reads a colon after the id, so the outline does too.
func TestSpecOutlineReadsAColonAsSeparator(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "f3.md"), []byte("# F3: Pagos: tarjeta\n\n## F3.1: Package: cobro\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := SpecOutline(root, "specs", []model.Task{{ID: "F3.1.T1", Phase: 3, SpecRef: "f3.md"}})
	if err != nil {
		t.Fatalf("SpecOutline: %v", err)
	}
	if got.Phases[3] != "Pagos: tarjeta" || got.Packages["3.1"] != "cobro" {
		t.Errorf("outline = %+v, want phase \"Pagos: tarjeta\" and package \"cobro\"", got)
	}
}

// A header quoted in a code fence names nothing, as in the parser.
func TestSpecOutlineSkipsCodeFences(t *testing.T) {
	root := t.TempDir()
	body := "```sh\n# F3: run this first\n## F3.1: and this\n```\n\n# F3 — Pagos\n\n## F3.1 — cobro\n"
	if err := os.WriteFile(filepath.Join(root, "f3.md"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := SpecOutline(root, "specs", []model.Task{{ID: "F3.1.T1", Phase: 3, SpecRef: "f3.md"}})
	if err != nil {
		t.Fatalf("SpecOutline: %v", err)
	}
	if got.Phases[3] != "Pagos" || got.Packages["3.1"] != "cobro" {
		t.Errorf("outline = %+v, want Pagos and cobro", got)
	}
}

func TestPackageKey(t *testing.T) {
	for id, want := range map[string]string{"F6.1.T1": "6.1", "F12.3.T10": "12.3", "gh-42": "", "F6.T1": ""} {
		if got := PackageKey(id); got != want {
			t.Errorf("PackageKey(%q) = %q, want %q", id, got, want)
		}
	}
}
