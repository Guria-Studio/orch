package appupdate

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEligibilityCodesInOrder(t *testing.T) {
	// Every fact against it: the codes come out one by one as each is mended.
	f := Facts{OffEnv: true, OffSetting: true, Dev: true, DMG: true, Translocated: true,
		NotWritable: true, NoSwapVolume: true, Unsigned: true}
	for _, step := range []struct {
		code string
		mend func()
	}{
		{"off-env", func() { f.OffEnv = false }},
		{"off-setting", func() { f.OffSetting = false }},
		{"dev", func() { f.Dev = false }},
		{"not-bundle", func() { f.Bundle = "/x/orch.app" }},
		{"dmg", func() { f.DMG = false }},
		{"translocated", func() { f.Translocated = false }},
		{"not-writable", func() { f.NotWritable = false }},
		{"volume", func() { f.NoSwapVolume = false }},
		{"unsigned", func() { f.Unsigned = false }},
		{"", func() {}},
	} {
		if got := Eligibility(f); got != step.code {
			t.Errorf("Eligibility = %q, want %q", got, step.code)
		}
		step.mend()
	}
}

// app makes a bundle in a folder of its own and gives that folder and the
// executable.
func app(t *testing.T) (string, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	exe := filepath.Join(mkdir(t, filepath.Join(dir, AppName, "Contents", "MacOS")), "orch")
	if err := os.WriteFile(exe, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, exe
}

func only(t *testing.T, dir string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 {
		t.Errorf("the probes left %v, %v", entries, err)
	}
}

func TestLocationProbes(t *testing.T) {
	dir, exe := app(t)
	f := Facts{}.Look(exe)
	if f.Bundle != filepath.Join(dir, AppName) || f.DMG || f.Translocated || f.NotWritable {
		t.Errorf("facts = %+v", f)
	}
	// Only macOS exchanges two folders.
	if f.NoSwapVolume != (runtime.GOOS != "darwin") {
		t.Errorf("NoSwapVolume = %v", f.NoSwapVolume)
	}
	only(t, dir)

	bare := filepath.Join(dir, "orch-bare")
	if err := os.WriteFile(bare, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if got := (Facts{}).Look(bare).Bundle; got != "" {
		t.Errorf("a bare executable is in %q", got)
	}
}

func TestLocationReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes anywhere")
	}
	dir, exe := app(t)
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a test folder
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(dir, 0o700) }() // #nosec G302
	if got := Eligibility(Facts{}.Look(exe)); got != "not-writable" {
		t.Errorf("Eligibility = %q", got)
	}
	// Off and dev builds try nothing.
	if f := (Facts{Dev: true}).Look(exe); f.NotWritable {
		t.Error("a dev build probed")
	}
}

func TestRoomFor(t *testing.T) {
	const need = uint64(800 << 20)
	at := func(n uint64) func(string) (uint64, error) {
		return func(string) (uint64, error) { return n, nil }
	}
	if err := RoomFor(at(need), 1<<20, "/a", "/b"); err != nil {
		t.Errorf("at the threshold: %v", err)
	}
	if err := RoomFor(at(need-1), 1<<20, "/a"); Reason(err) != ReasonDisk {
		t.Errorf("just below it: %v", err)
	}
	second := func(p string) (uint64, error) {
		if p == "/b" {
			return 0, nil
		}
		return need, nil
	}
	if RoomFor(second, 1, "/a", "/b") == nil {
		t.Error("a full second volume passed")
	}
	if RoomFor(func(string) (uint64, error) { return 0, errors.New("x") }, 1, "/a") == nil {
		t.Error("unknown space passed")
	}
	missing := func(p string) (uint64, error) {
		if p != "/a" {
			return 0, fs.ErrNotExist
		}
		return need, nil
	}
	if err := RoomFor(missing, 1, "/a/b/c"); err != nil {
		t.Errorf("a folder not made yet: %v", err)
	}
	if n, err := FreeBytes(t.TempDir()); runtime.GOOS == "darwin" && (err != nil || n == 0) {
		t.Errorf("FreeBytes = %d, %v", n, err)
	}
}
