package main

import (
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeGzBundle writes the four server builds gzipped (each uncompressed
// binary is prefix+name) and a SHA256SUMS of the uncompressed bytes, as
// `build:server` does, into dir.
func writeGzBundle(t *testing.T, dir, prefix string) {
	t.Helper()
	var sums strings.Builder
	for _, p := range serverPlatforms {
		name := serverBinName(p.OS, p.Arch)
		var gz bytes.Buffer
		w := gzip.NewWriter(&gz)
		if _, err := w.Write([]byte(prefix + name)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".gz"), gz.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
		sums.WriteString(digestOf(prefix+name) + "  " + name + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, serverSumsName), []byte(sums.String()), 0o600); err != nil {
		t.Fatal(err)
	}
}

// testResolver is a resolver over a bundle in dir (nil dir: no bundle), a
// home and a PATH that holds orch at onPath ("" for none).
func testResolver(t *testing.T, dir, onPath string) *orchResolver {
	t.Helper()
	home := t.TempDir()
	return &orchResolver{
		goos: "darwin", goarch: "arm64", home: home,
		bundle: func() (*ServerBinaries, error) {
			if dir == "" {
				return nil, noServerBinary("", "")
			}
			return openServerBinaries([]string{dir}, "v1.2.3")
		},
		lookPath: func(string) (string, error) {
			if onPath == "" {
				return "", errors.New("not found")
			}
			return onPath, nil
		},
	}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- a test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// The app runs the orch it ships before any on PATH: unpacked once under
// ~/.orch/bin/<install key>/orch (the layout a server gets, which `orch
// upgrade` leaves to the app), checked against SHA256SUMS.
func TestLocalOrchPrefersTheBundledBuild(t *testing.T) {
	dir := t.TempDir()
	writeGzBundle(t, dir, "orch built for ")
	r := testResolver(t, dir, "/usr/local/bin/orch")

	got := r.resolve()
	if got.Source != orchBundled {
		t.Fatalf("resolve = %+v, want the bundled orch", got)
	}
	want := filepath.Join(r.home, ".orch", "bin", installKey("v1.2.3", digestOf("orch built for orch_darwin_arm64")), "orch")
	if got.Path != want {
		t.Errorf("path = %s, want %s", got.Path, want)
	}
	if b := readFile(t, got.Path); b != "orch built for orch_darwin_arm64" {
		t.Errorf("unpacked %q, want the host arch's build", b)
	}
	if st, err := os.Stat(got.Path); err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("unpacked binary is not executable: %v %v", st, err)
	}

	// A copy changed on disk is not run: it is unpacked again.
	if err := os.WriteFile(got.Path, []byte("tampered"), 0o700); err != nil { // #nosec G306 -- a test binary
		t.Fatal(err)
	}
	again := testResolver(t, dir, "")
	again.home = r.home
	if p := again.resolve(); p.Path != want || readFile(t, want) != "orch built for orch_darwin_arm64" {
		t.Errorf("after tampering resolve = %+v, file %q", p, readFile(t, want))
	}
}

// With no bundle (a `go run`, a dev build without build:server) the orch on
// PATH is used; with neither there is none.
func TestLocalOrchFallsBackToPath(t *testing.T) {
	if got := testResolver(t, "", "/opt/homebrew/bin/orch").resolve(); got.Source != orchOnPath || got.Path != "/opt/homebrew/bin/orch" {
		t.Errorf("no bundle: %+v, want the PATH orch", got)
	}
	if got := testResolver(t, "", "").resolve(); got.Path != "" || got.Source != "" {
		t.Errorf("neither: %+v, want none", got)
	}
}

// A bundle whose binary does not match SHA256SUMS is never unpacked as the
// app's orch; PATH answers instead.
func TestLocalOrchRefusesABundleThatFailsItsChecksum(t *testing.T) {
	dir := t.TempDir()
	writeGzBundle(t, dir, "good ")
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write([]byte("evil"))
	_ = w.Close()
	if err := os.WriteFile(filepath.Join(dir, "orch_darwin_arm64.gz"), gz.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	r := testResolver(t, dir, "/usr/local/bin/orch")
	if got := r.resolve(); got.Source != orchOnPath {
		t.Errorf("resolve = %+v, want the PATH orch", got)
	}
	matches, _ := filepath.Glob(filepath.Join(r.home, ".orch", "bin", "*", "orch"))
	if len(matches) != 0 {
		t.Errorf("a binary that failed its checksum was left at %v", matches)
	}
}

// A host the bundle has no build for (or a platform it is not built for)
// falls back to PATH.
func TestLocalOrchOtherPlatformFallsBack(t *testing.T) {
	dir := t.TempDir()
	writeGzBundle(t, dir, "x ")
	r := testResolver(t, dir, "/usr/bin/orch")
	r.goos, r.goarch = "windows", "amd64"
	if got := r.resolve(); got.Source != orchOnPath {
		t.Errorf("resolve = %+v, want the PATH orch", got)
	}
}

// Settings says when the orch the app runs is not the app's version: a PATH
// orch of another release. A dev app (or an orch that would not answer) has
// nothing to compare.
func TestOrchVersionMismatch(t *testing.T) {
	cases := []struct {
		app, out string
		want     bool
	}{
		{"v0.31.0", "orch version v0.31.0", false},
		{"v0.31.0", "orch version v0.30.2\n", true},
		{"v0.31.0", "orch version dev", true},
		{"dev", "orch version v0.30.2", false},
		{"v0.31.0", "", false},
		{"v0.31.0", "unknown", false},
	}
	for _, c := range cases {
		if got := orchVersionMismatch(c.app, c.out); got != c.want {
			t.Errorf("orchVersionMismatch(%q, %q) = %v, want %v", c.app, c.out, got, c.want)
		}
	}
}

// Settings > About names the orch the app runs, where it came from, and
// flags a PATH orch of another version than the app's.
func TestAboutNamesTheOrchAndAMismatch(t *testing.T) {
	bin := t.TempDir()
	fake := filepath.Join(bin, "orch")
	if err := os.WriteFile(fake, []byte("#!/bin/sh\necho 'orch version v0.1.0'\n"), 0o700); err != nil { // #nosec G306 -- a test binary that must run
		t.Fatal(err)
	}
	r := testResolver(t, "", fake)
	defer func(f func() *orchResolver, v string) { appOrch, version = f, v }(appOrch, version)
	appOrch = func() *orchResolver { return r }
	version = "v0.2.0"

	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	a := p.About()
	if a.Orch != fake || a.OrchSource != orchOnPath || a.OrchVersion != "orch version v0.1.0" || !a.OrchMismatch {
		t.Errorf("About = %+v, want the PATH orch flagged as another version", a)
	}
	version = "v0.1.0"
	if a := p.About(); a.OrchMismatch {
		t.Errorf("same version flagged: %+v", a)
	}
}

// Settings > Command line says whether a terminal finds `orch`: the PATH one,
// whichever orch the app itself runs, and "" when there is none. It also
// says whether this host can keep the Mac awake (macOS only).
func TestAboutNamesTheOrchOnPath(t *testing.T) {
	defer func(f func() *orchResolver) { appOrch = f }(appOrch)
	dir := t.TempDir()
	writeGzBundle(t, dir, "bundled ")
	appOrch = func() *orchResolver { return testResolver(t, dir, "/opt/homebrew/bin/orch") }
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json"), awake: &keepAwake{goos: "darwin"}}
	if a := p.About(); a.OnPath != "/opt/homebrew/bin/orch" || a.OrchSource != orchBundled || !a.KeepAwake {
		t.Errorf("About = %+v, want the bundled orch run, the PATH one named and keep-awake offered", a)
	}
	appOrch = func() *orchResolver { return testResolver(t, dir, "") }
	p.awake = &keepAwake{goos: "linux"}
	if a := p.About(); a.OnPath != "" || a.KeepAwake {
		t.Errorf("About = %+v, want no PATH orch and no keep-awake off macOS", a)
	}
}

// What this Mac's host runs (`orch init`): the resolved orch by default, a
// test's fake when set, and plain "orch" (never "", which would run the app
// itself) when there is none.
func TestOrchBin(t *testing.T) {
	defer func(f func() *orchResolver, c string) { appOrch, orchCommand = f, c }(appOrch, orchCommand)
	appOrch = func() *orchResolver { return testResolver(t, "", "/opt/homebrew/bin/orch") }
	if got := orchBin(); got != "/opt/homebrew/bin/orch" {
		t.Errorf("orchBin = %q, want the resolved orch", got)
	}
	appOrch = func() *orchResolver { return testResolver(t, "", "") }
	if got := orchBin(); got != "orch" {
		t.Errorf("orchBin with none = %q, want plain orch", got)
	}
	orchCommand = "/tmp/fake-orch"
	if got := orchBin(); got != "/tmp/fake-orch" {
		t.Errorf("orchBin = %q, want the test's", got)
	}
}
