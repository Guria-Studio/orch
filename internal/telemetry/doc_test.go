package telemetry_test

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// docNames is the first column of the table under one heading of
// docs/TELEMETRY.md, sorted.
func docNames(t *testing.T, heading string) []string {
	t.Helper()
	doc, err := os.ReadFile("../../docs/TELEMETRY.md")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, found := strings.Cut(string(doc), "\n"+heading+"\n")
	if !found {
		t.Fatalf("docs/TELEMETRY.md has no %q", heading)
	}
	if next := regexp.MustCompile(`(?m)^#{1,3} `).FindStringIndex(rest); next != nil {
		rest = rest[:next[0]]
	}
	var names []string
	for _, m := range regexp.MustCompile("(?m)^\\| `([a-z_-]+)` \\|").FindAllStringSubmatch(rest, -1) {
		names = append(names, m[1])
	}
	slices.Sort(names)
	return names
}

// The reasons a person may be given are the documented ones.
func TestDocumentedReasons(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "switch.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var reasons []string
	ast.Inspect(file, func(n ast.Node) bool {
		spec, ok := n.(*ast.ValueSpec)
		if !ok {
			return true
		}
		if typ, ok := spec.Type.(*ast.Ident); ok && typ.Name == "Reason" && len(spec.Values) == 1 {
			if lit, ok := spec.Values[0].(*ast.BasicLit); ok {
				if reason, err := strconv.Unquote(lit.Value); err == nil && reason != "" {
					reasons = append(reasons, reason)
				}
			}
		}
		return true
	})
	slices.Sort(reasons)
	if got := docNames(t, "### Why nothing is sent"); len(reasons) == 0 || !slices.Equal(got, reasons) {
		t.Errorf("reasons:\ndocumented %q\n      code %q", got, reasons)
	}
}

func TestDocumentedUsageEvent(t *testing.T) {
	var want []string
	for f := range reflect.TypeFor[telemetry.Event]().Fields() {
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		want = append(want, name)
	}
	slices.Sort(want)
	if got := docNames(t, "### Exactly what one usage event carries"); !slices.Equal(got, want) {
		t.Errorf("usage event:\ndocumented %q\n      sent %q", got, want)
	}
}

// How long a server holds a yes from a computer that went quiet.
func TestDocumentedQuiet(t *testing.T) {
	doc, err := os.ReadFile("../../docs/TELEMETRY.md")
	if err != nil {
		t.Fatal(err)
	}
	row := fmt.Sprintf("| A yes from a computer that went quiet ends after | %d s |", int(wire.DeadAfter/time.Second))
	if !strings.Contains(string(doc), "\n"+row+"\n") {
		t.Errorf("docs/TELEMETRY.md lacks the row %q", row)
	}
}
