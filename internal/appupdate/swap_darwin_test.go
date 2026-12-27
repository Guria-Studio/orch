package appupdate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// The system's own calls, in a temporary folder: clonefile, renamex_np,
// plutil, the syncs and the eligibility probes. Signing is checked by the
// desktop module's end-to-end test.
func TestSwapWithTheSystemCalls(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	app := func(at, version string) string {
		for name, body := range map[string]string{
			"Contents/Info.plist": `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict>` +
				`<key>CFBundleShortVersionString</key><string>` + version + `</string>` +
				`<key>CFBundleExecutable</key><string>orch</string></dict></plist>`,
			"Contents/MacOS/orch": "#!/bin/sh\n[ \"$1\" = --self-check ] && echo v" + version + "\n",
		} {
			mkdir(t, filepath.Dir(filepath.Join(at, name)))
			if err := os.WriteFile(filepath.Join(at, name), []byte(body), 0o700); err != nil { // #nosec G306 -- a fixture
				t.Fatal(err)
			}
		}
		return at
	}
	target := app(filepath.Join(root, "Apps", AppName), "0.30.0")
	store := testStore(filepath.Join(root, "updates"))
	staged := app(filepath.Join(root, "updates", "v0.31.0", AppName), "0.31.0")
	if err := os.Symlink("MacOS/orch", filepath.Join(staged, "Contents", "link")); err != nil {
		t.Fatal(err)
	}
	if err := store.Update(func(s *State) { s.Ready = &ReadyUpdate{Version: "v0.31.0", SHA256: "aa"} }); err != nil {
		t.Fatal(err)
	}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return exec.CommandContext(ctx, name, args...).CombinedOutput() // #nosec G204 -- plutil and the fixture
	}
	s := NewSwapper(store, target, "v0.30.0", run)
	s.ParentEnded = func() bool { return true }
	s.Verify = func(context.Context, string, string, string) error { return nil }
	if err := s.Swap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	if got, err := BundleVersion(context.Background(), run, target); err != nil || got != "v0.31.0" {
		t.Errorf("installed %q, %v", got, err)
	}
	if to, err := os.Readlink(filepath.Join(target, "Contents", "link")); err != nil || to != "MacOS/orch" {
		t.Errorf("the link: %q, %v", to, err)
	}
	entries, err := os.ReadDir(filepath.Join(root, "Apps"))
	if err != nil || len(entries) != 1 {
		t.Errorf("beside the app: %v, %v", entries, err)
	}
}
