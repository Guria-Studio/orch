package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// install-skills writes outside the project, into the agent CLIs' own skills
// directories: even a dry run names each file it would write, so the operator
// sees where before anything is written.
func TestInstallSkillsDryRunNamesWhereItWouldWrite(t *testing.T) {
	dir := t.TempDir()
	var out bytes.Buffer
	if err := runInstallSkills(&out, installSkillsArgs{path: dir, dryRun: true, targets: []string{"claude"}, names: []string{"orch"}}); err != nil {
		t.Fatal(err)
	}
	want := "orch -> " + filepath.Join(dir, "orch", "SKILL.md") + " (claude)"
	if !strings.Contains(out.String(), want) {
		t.Errorf("dry run said:\n%s\nwant a line naming %q", out.String(), want)
	}
	if _, err := os.Stat(filepath.Join(dir, "orch")); !os.IsNotExist(err) {
		t.Error("--dry-run wrote under --path")
	}
}
