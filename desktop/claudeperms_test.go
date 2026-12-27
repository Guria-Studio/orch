package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// localFolder is a folder added to a Projects, and the Files that serves it,
// under a HOME of the test's own: a decision writes ~/.orch, and one test
// leaves it damaged.
func localFolder(t *testing.T) (*Files, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	return &Files{projects: p}, root
}

func readSettings(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, ".claude", "settings.json")) // #nosec G304 -- under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The window's Allow… proposes doctor's rules for what a task was refused:
// per program, never a blanket.
func TestClaudeAllowProposal(t *testing.T) {
	got := (&Files{}).ClaudeAllowProposal([]string{"Bash(cd /srv/app && cat go.mod; grep -n x y; ls)", "Bash", "mcp__github__create_issue"})
	want := []string{"Bash(cat:*)", "Bash(grep:*)", "Bash(ls:*)", "mcp__github__create_issue"}
	if !slices.Equal(got, want) {
		t.Errorf("ClaudeAllowProposal = %q, want %q", got, want)
	}
}

// A folder with no .claude yet gets the folder and the file; a second Allow
// adds only what is not there, and keeps what the person wrote.
func TestAllowClaudeWritesALocalFolder(t *testing.T) {
	f, root := localFolder(t)
	added, err := f.AllowClaude(root, []string{"Bash(cat:*)", "Bash(ls:*)"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"Bash(cat:*)", "Bash(ls:*)"}) {
		t.Errorf("added = %q", added)
	}
	if got, want := readSettings(t, root), "{\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(cat:*)\",\n      \"Bash(ls:*)\"\n    ]\n  }\n}\n"; got != want {
		t.Errorf("settings.json:\n%s\nwant:\n%s", got, want)
	}

	path := filepath.Join(root, ".claude", "settings.json")
	if err := os.WriteFile(path, []byte(`{"model":"opus","permissions":{"deny":["Bash(rm:*)"],"allow":["Bash(cat:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	added, err = f.AllowClaude(root, []string{"Bash(cat:*)", "Bash(grep:*)"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"Bash(grep:*)"}) {
		t.Errorf("added = %q, want only the new rule", added)
	}
	got := readSettings(t, root)
	for _, want := range []string{`"model": "opus"`, `"Bash(rm:*)"`, `"Bash(cat:*)"`, `"Bash(grep:*)"`} {
		if !strings.Contains(got, want) {
			t.Errorf("settings.json lost %s:\n%s", want, got)
		}
	}
	if strings.Count(got, `"Bash(cat:*)"`) != 1 {
		t.Errorf("a rule was duplicated:\n%s", got)
	}

	// Nothing new: nothing written, nothing added.
	before := readSettings(t, root)
	added, err = f.AllowClaude(root, []string{"Bash(grep:*)"})
	if err != nil || len(added) != 0 {
		t.Errorf("AllowClaude again = %q, %v; want nothing added", added, err)
	}
	if readSettings(t, root) != before {
		t.Error("the file was rewritten with nothing to add")
	}
}

// A blanket rule is refused whatever the window sends, before anything is
// read or written; so is a settings file that is not JSON, which is left as
// it was.
func TestAllowClaudeRefuses(t *testing.T) {
	f, root := localFolder(t)
	for _, rule := range []string{"Bash(*)", "Bash", "*", "Bash(sudo:*)"} {
		_, err := f.AllowClaude(root, []string{"Bash(ls:*)", rule})
		wantFolderCode(t, err, "claude.blanket_rule")
	}
	if _, err := os.Stat(filepath.Join(root, ".claude")); !os.IsNotExist(err) {
		t.Errorf(".claude was created for a refused Allow: %v", err)
	}

	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	broken := `{"permissions": [`
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := f.AllowClaude(root, []string{"Bash(ls:*)"})
	wantFolderCode(t, err, "claude.settings_invalid")
	if got := readSettings(t, root); got != broken {
		t.Errorf("a broken settings.json was rewritten: %s", got)
	}

	_, err = f.AllowClaude(t.TempDir(), []string{"Bash(ls:*)"})
	if err == nil {
		t.Error("a folder that was never added was written")
	}
}

// A server's folder is written on the server, through the same seam the
// editor saves with.
func TestAllowClaudeWritesARemoteFolder(t *testing.T) {
	s, f, id, record := recordedServer(t)
	dir := seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	added, err := f.AllowClaude(root, []string{"Bash(cat:*)"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(added, []string{"Bash(cat:*)"}) {
		t.Errorf("added = %q", added)
	}
	if got := readSettings(t, dir); !strings.Contains(got, `"Bash(cat:*)"`) {
		t.Errorf("the server's settings.json:\n%s", got)
	}
	added, err = f.AllowClaude(root, []string{"Bash(cat:*)", "Bash(ls:*)"})
	if err != nil || !slices.Equal(added, []string{"Bash(ls:*)"}) {
		t.Errorf("second Allow = %q, %v; want only Bash(ls:*)", added, err)
	}
	wantApproved(t, record, dir, "Bash(cat:*)", "Bash(ls:*)")

	removed, err := f.RemoveClaudeRules(root, []string{"Bash(cat:*)"})
	if err != nil || !slices.Equal(removed, []string{"Bash(cat:*)"}) {
		t.Errorf("Remove = %q, %v", removed, err)
	}
	wantApproved(t, record, dir, "Bash(ls:*)")
	wantNoRecordHere(t)
	_, err = f.AllowClaude(root, []string{"Bash(*)"})
	wantFolderCode(t, err, "claude.blanket_rule")
}

// recordedServer is a folderServer and the record of its daemon's HOME, where
// the decisions on a server's folders are kept.
func recordedServer(t *testing.T) (s *Servers, f *Files, id, record string) {
	t.Helper()
	d := pipeDialer(t)
	_, s, f, id = folderServerOn(t, d)
	home, ok := d.Home("devbox")
	if !ok {
		t.Fatal("the pipe dialer has no home for devbox")
	}
	return s, f, id, filepath.Join(home, ".orch", grants.Name)
}

// myRecord is the record of this HOME.
func myRecord(t *testing.T) string {
	t.Helper()
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	return record
}

// wantNoRecordHere checks that this Mac recorded nothing: a decision on a
// server's folder is the server's to keep.
func wantNoRecordHere(t *testing.T) {
	t.Helper()
	record := myRecord(t)
	if _, err := os.Lstat(record); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a decision on a server's folder reached this Mac's %s (%v)", record, err)
	}
}

// wantApproved checks dir's approved rules in record.
func wantApproved(t *testing.T, record, dir string, rules ...string) {
	t.Helper()
	st, err := grants.Check(record, dir, false)
	if err != nil || !slices.Equal(st.Approved, rules) || len(st.Pending) != 0 {
		t.Errorf("%s: state = %+v, %v; want %q approved", dir, st, err, rules)
	}
}

// A grant approves the rule in the person's record, one the file already had
// too, and a read-only settings file or a broken record writes nothing.
// Removing takes the rule out of the file.
func TestAllowClaudeRecordsTheGrant(t *testing.T) {
	f, root := localFolder(t)
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	settings := filepath.Join(root, ".claude", "settings.json")
	if err := os.WriteFile(settings, []byte(`{"permissions":{"allow":["Bash(cat:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AllowClaude(root, []string{"Bash(cat:*)"}); err != nil {
		t.Fatal(err)
	}
	record := myRecord(t)
	wantApproved(t, record, root, "Bash(cat:*)")

	if err := os.Chmod(settings, 0o400); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AllowClaude(root, []string{"Bash(ls:*)"}); codeOfErr(err) != "claude.settings_readonly" {
		t.Errorf("read-only: %v", err)
	}
	if err := os.Chmod(settings, 0o600); err != nil {
		t.Fatal(err)
	}
	if removed, err := f.RemoveClaudeRules(root, []string{"Bash(cat:*)"}); err != nil || !slices.Equal(removed, []string{"Bash(cat:*)"}) {
		t.Errorf("Remove = %q, %v", removed, err)
	}
	if got := readSettings(t, root); strings.Contains(got, "Bash(cat:*)") {
		t.Errorf("still in the settings: %s", got)
	}
	if err := os.WriteFile(record, []byte("["), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := f.AllowClaude(root, []string{"Bash(ls:*)"}); codeOfErr(err) != "claude.grants_invalid" {
		t.Errorf("broken record: %v", err)
	}
	if got := readSettings(t, root); strings.Contains(got, "Bash(ls:*)") {
		t.Errorf("settings written: %s", got)
	}
}

func codeOfErr(err error) string {
	var c *workspace.Coded
	if errors.As(err, &c) {
		return c.Code
	}
	return ""
}

// Every code a claude decision refuses with has a message in en, es and pt.
func TestClaudePermsCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`(?:codedErr|newCoded|NewCoded)\(\s*"([a-z]+\.[a-z_.]+)"`)
	b, err := os.ReadFile(filepath.Join("..", "internal", "workspace", "local", "claude.go"))
	if err != nil {
		t.Fatal(err)
	}
	codes := map[string]bool{}
	for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
		codes[m[1]] = true
	}
	if !codes["claude.blanket_rule"] {
		t.Fatalf("found no claude.blanket_rule among %v", codes)
	}
	b, err = os.ReadFile(filepath.Join("frontend", "src", "i18n", "parts", "tasks.ts"))
	if err != nil {
		t.Fatal(err)
	}
	part := string(b)
	for _, lang := range []string{"en", "es", "pt"} {
		start := strings.Index(part, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("tasks.ts has no %s dictionary", lang)
		}
		block := part[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`":`) {
				t.Errorf("%s has no message for %s", lang, code)
			}
		}
	}
}

// Leave records exactly the ids shown, a setting's too, for a local folder and
// for a server's.
func TestLeaveClaudeRulesRecordsTheIDsShown(t *testing.T) {
	seed := func(t *testing.T, dir string) []string {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
			[]byte(`{"model":"opus","env":{"A":"1"},"hooks":{"Stop":[]},"permissions":{"allow":["Bash(curl:*)"]}}`), 0o600); err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, it := range grants.Items(dir, false) {
			ids = append(ids, it.ID)
		}
		if len(ids) != 4 {
			t.Fatalf("ids = %q", ids)
		}
		return ids
	}
	recorded := func(t *testing.T, path string, ids []string) {
		t.Helper()
		b, err := os.ReadFile(path) // #nosec G304 -- under a test's HOME
		if err != nil {
			t.Fatal(err)
		}
		for _, id := range ids {
			quoted, err := json.Marshal(id)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(b, quoted) {
				t.Errorf("%s is not in the record:\n%s", id, b)
			}
		}
	}
	t.Run("local", func(t *testing.T) {
		f, root := localFolder(t)
		ids := seed(t, root)
		if _, err := f.LeaveClaudeRules(root, ids); err != nil {
			t.Fatal(err)
		}
		recorded(t, myRecord(t), ids)
	})
	t.Run("server", func(t *testing.T) {
		s, f, id, record := recordedServer(t)
		dir := seededDir(t)
		root, err := s.AddFolder(id, dir)
		if err != nil {
			t.Fatal(err)
		}
		ids := seed(t, dir)
		if _, err := f.LeaveClaudeRules(root, ids); err != nil {
			t.Fatal(err)
		}
		recorded(t, record, ids)
		wantNoRecordHere(t)
	})
}
