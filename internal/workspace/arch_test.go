package workspace

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The seam links into the server binary and into the desktop: no package
// under internal/workspace may import the window toolkit or cgo (arch 002,
// C1 and D1). Test files are checked too: a fake that pulls in Wails would
// still make `go test` need it.

// forbiddenImports returns the import paths among literals (as written in the
// source, quoted) that the seam may not use. A literal that does not unquote
// is an error naming the file and the literal.
func forbiddenImports(file string, literals []string) ([]string, error) {
	var bad []string
	for _, lit := range literals {
		p, err := strconv.Unquote(lit)
		if err != nil {
			return nil, &importLiteralError{file: file, literal: lit, err: err}
		}
		if p == "C" || p == "github.com/wailsapp" || strings.HasPrefix(p, "github.com/wailsapp/") {
			bad = append(bad, p)
		}
	}
	return bad, nil
}

type importLiteralError struct {
	file, literal string
	err           error
}

func (e *importLiteralError) Error() string {
	return e.file + ": import " + e.literal + " does not unquote: " + e.err.Error()
}

func TestSeamImportsNoWailsOrCgo(t *testing.T) {
	fset := token.NewFileSet()
	files := 0
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") {
			return err
		}
		f, err := parser.ParseFile(fset, path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		files++
		literals := make([]string, 0, len(f.Imports))
		for _, imp := range f.Imports {
			literals = append(literals, imp.Path.Value)
		}
		bad, err := forbiddenImports(path, literals)
		if err != nil {
			t.Fatal(err)
		}
		for _, p := range bad {
			t.Errorf("%s imports %s: the workspace seam takes no Wails and no cgo", path, p)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if files < 4 { // the walk still sees this package's sources
		t.Fatalf("checked only %d Go files under internal/workspace", files)
	}
}

// The rule fails on a fake import list that pulls in Wails or cgo, and
// passes the standard library and orch's own packages.
func TestForbiddenImportsRule(t *testing.T) {
	bad, err := forbiddenImports("fake.go", []string{
		`"context"`,
		`"github.com/wailsapp/wails/v3"`,
		`"github.com/Guria-Studio/orch/internal/model"`,
		`"github.com/wailsapp/wails/v3/pkg/application"`,
		`"C"`,
		"`net`",
	})
	if err != nil {
		t.Fatalf("forbiddenImports: %v", err)
	}
	want := []string{"github.com/wailsapp/wails/v3", "github.com/wailsapp/wails/v3/pkg/application", "C"}
	if strings.Join(bad, ",") != strings.Join(want, ",") {
		t.Errorf("forbiddenImports = %q, want %q", bad, want)
	}

	_, err = forbiddenImports("fake.go", []string{`"context`})
	if err == nil || !strings.Contains(err.Error(), "fake.go") || !strings.Contains(err.Error(), `"context`) {
		t.Errorf("a literal that does not unquote: err = %v, want one naming fake.go and the literal", err)
	}
}
