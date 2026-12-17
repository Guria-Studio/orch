// Guards THIRD_PARTY_NOTICES.md against a new Go dependency shipping without
// its notice. The full file is regenerated with scripts/notices/main.go (which
// also covers the desktop module and the JavaScript bundles); this only checks
// the CLI's own module paths (not versions, so a dependency bump does not
// fail CI), which needs no network and no node_modules.
package scripts

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestThirdPartyNoticesListEveryLinkedModule(t *testing.T) {
	notices, err := os.ReadFile(filepath.Join("..", "THIRD_PARTY_NOTICES.md"))
	if err != nil {
		t.Fatalf("read THIRD_PARTY_NOTICES.md: %v", err)
	}
	for _, goos := range []string{"linux", "darwin"} {
		cmd := exec.Command("go", "list", "-deps", "-f", "{{with .Module}}{{.Path}} {{.Version}}{{end}}", "./cmd/orch")
		cmd.Dir = ".."
		cmd.Env = append(os.Environ(), "GOOS="+goos, "CGO_ENABLED=0")
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("go list (%s): %v", goos, err)
		}
		for _, line := range strings.Split(string(out), "\n") {
			f := strings.Fields(line)
			if len(f) != 2 || strings.HasPrefix(f[0], "github.com/Guria-Studio/orch") {
				continue
			}
			if !strings.Contains(string(notices), "| "+f[0]+" | ") {
				t.Errorf("%s %s (linked into orch for %s) is not in THIRD_PARTY_NOTICES.md; regenerate it: go run scripts/notices/main.go > THIRD_PARTY_NOTICES.md", f[0], f[1], goos)
			}
		}
	}
}
