package choice

import (
	"os"
	"path/filepath"
	"testing"
)

// The person's own home is never "the project you are in", whatever it holds;
// a HOME pointed at a repository still is.
func TestAHomeThatLooksLikeAProject(t *testing.T) {
	home, repo := t.TempDir(), t.TempDir()
	before := ownHome
	ownHome = func() string { return home }
	t.Cleanup(func() { ownHome = before })
	for _, dir := range []string{home, repo} {
		for name, body := range map[string]string{"tasks.json": "{}", ".orch/telemetry.json": `{"noticeVersion":1}`, "sub/x": ""} {
			file := filepath.Join(dir, name)
			if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	t.Setenv("HOME", home)
	for _, wd := range []string{home, filepath.Join(home, "sub")} {
		t.Chdir(wd)
		if c, err := Load(); err != nil || c.NoticeVersion != 1 {
			t.Errorf("from %s: %+v, %v", wd, c, err)
		}
	}
	t.Setenv("HOME", repo)
	t.Chdir(filepath.Join(repo, "sub"))
	if _, err := Load(); err == nil {
		t.Error("a HOME set to a repository was read")
	}
}
