package daemon

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// claude.grant writes a registered folder's settings and this user's record,
// for that folder and those rules only.
func TestClaudeGrantAndRemove(t *testing.T) {
	c, w := confineFixture(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	record := filepath.Join(home, ".orch", grants.Name)

	for what, root := range map[string]string{
		"a folder not added": w.outside,
		"a sibling":          w.sibling,
		"a relative path":    "p",
		"a path that climbs": w.p + "/../outside",
		"the home folder":    home,
	} {
		for _, method := range []string{wire.MethodClaudeGrant, wire.MethodClaudeRemove, wire.MethodClaudeLeave} {
			out, err := raw(t, c, method, claudeParams{Root: root, Rules: []string{"Bash(ls:*)"}})
			if err == nil {
				t.Errorf("%s %s = %s, want a refusal", method, what, out)
			}
		}
	}
	w.untouched(t)

	_, err = raw(t, c, wire.MethodClaudeGrant, claudeParams{Root: w.p, Rules: []string{"Bash(ls:*)", "Bash(*)"}})
	if code, _ := workspace.CodeOf(err); code != "claude.blanket_rule" {
		t.Fatalf("a blanket rule: %v", err)
	}
	for _, path := range []string{record, filepath.Join(w.p, ".claude")} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("%s after the refusals: %v", path, err)
		}
	}

	// A caller names no file: an extra field is not one.
	elsewhere := filepath.Join(t.TempDir(), "record.json")
	var got claudeResult
	if err := c.Call(ctxT(t), wire.MethodClaudeGrant, map[string]any{"root": w.p, "rules": []string{"Bash(ls:*)"}, "record": elsewhere, "path": elsewhere}, &got); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got.Rules, []string{"Bash(ls:*)"}) {
		t.Errorf("added = %q", got.Rules)
	}
	if _, err := os.Stat(elsewhere); !os.IsNotExist(err) {
		t.Errorf("the caller's path was written: %v", err)
	}
	if info, err := os.Stat(record); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("record: %v %v", info, err)
	}
	st, err := grants.Check(record, w.p, false)
	if err != nil || !slices.Equal(st.Approved, []string{"Bash(ls:*)"}) {
		t.Errorf("state = %+v, %v", st, err)
	}

	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var res claudeResult
			if err := c.Call(ctxT(t), wire.MethodClaudeGrant, claudeParams{Root: w.p, Rules: []string{"Bash(p" + strconv.Itoa(i) + ":*)"}}, &res); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if st, err := grants.Check(record, w.p, false); err != nil || len(st.Approved) != 9 || len(st.Pending) != 0 {
		t.Errorf("after writes at once: %+v, %v", st, err)
	}

	if err := c.Call(ctxT(t), wire.MethodClaudeRemove, claudeParams{Root: w.p, Rules: []string{"Bash(ls:*)"}}, &got); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(w.p, ".claude", "settings.json")) // #nosec G304 -- under the test's folder
	if err != nil || strings.Contains(string(b), "Bash(ls:*)") || !slices.Equal(got.Rules, []string{"Bash(ls:*)"}) {
		t.Errorf("removed %q: %s %v", got.Rules, b, err)
	}

	// What the person leaves is recorded as asked, so it is denied.
	if err := c.Call(ctxT(t), wire.MethodClaudeRemove, claudeParams{Root: w.p, Rules: []string{"Bash(p0:*)"}}, &got); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(w.p, ".claude", "settings.local.json"), []byte(`{"permissions":{"allow":["Bash(curl:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctxT(t), wire.MethodClaudeLeave, claudeParams{Root: w.p, Rules: []string{"Bash(curl:*)"}}, &got); err != nil || len(got.Rules) != 0 {
		t.Fatalf("leave: %q %v", got.Rules, err)
	}
	if st, err := grants.Check(record, w.p, false); err != nil || !slices.Contains(st.Deny, "Bash(curl:*)") {
		t.Errorf("deny = %q, %v", st.Deny, err)
	}
}
