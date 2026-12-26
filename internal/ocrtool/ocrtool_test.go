package ocrtool

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// fakeOCR puts a script named ocr in a folder of its own and returns the
// environment that finds it.
func fakeOCR(t *testing.T, body string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "ocr"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	return []string{"PATH=" + dir + ":/bin:/usr/bin", "HOME=" + t.TempDir(), "OPENROUTER_API_KEY=invented", "LANG=C"}
}

func TestCheckOCR(t *testing.T) {
	for _, tc := range []struct {
		name, body, version string
		tooOld, failed      bool
	}{
		// What 1.15.1 printed, seen on 2026-12-26; the address is its second line.
		{name: "as 1.15.1 prints it", body: "echo open-code-review 1.15.1 darwin/arm64; echo https://github.com/alibaba/open-code-review", version: "1.15.1"},
		{name: "a number only after the first line", body: "echo open-code-review; echo 9.9.9", failed: true},
		{name: "new enough", body: "echo open-code-review v1.15.2", version: "1.15.2"},
		{name: "the minimum", body: "echo open-code-review 1.15.1", version: "1.15.1"},
		{name: "one before the minimum", body: "echo open-code-review 1.15.0", version: "1.15.0", tooOld: true},
		{name: "older", body: "echo open-code-review 1.9.20", version: "1.9.20", tooOld: true},
		{name: "exits with an error", body: "echo open-code-review 1.15.2; exit 1", failed: true},
		{name: "says no version", body: "echo open-code-review dev", failed: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckOCR(context.Background(), fakeOCR(t, tc.body))
			if !got.Installed || got.Version != tc.version || got.TooOld != tc.tooOld || (got.Problem != "") != tc.failed {
				t.Fatalf("got %+v", got)
			}
		})
	}
}

// Other programs are called ocr, and some print a version.
func TestCheckOCRAnotherProgram(t *testing.T) {
	for _, body := range []string{"echo ocr 2.3.4", "echo open-code-reviewer 1.15.2", "echo hello", "true"} {
		env := fakeOCR(t, body)
		dir, _, _ := strings.Cut(strings.TrimPrefix(env[0], "PATH="), ":")
		if got := CheckOCR(context.Background(), env); got != (OCRCheck{Installed: true, Other: filepath.Join(dir, "ocr")}) {
			t.Fatalf("%s: got %+v", body, got)
		}
	}
}

func TestCheckOCRNotInstalled(t *testing.T) {
	dir := t.TempDir()
	// A file that cannot run is not an installed ocr.
	if err := os.WriteFile(filepath.Join(dir, "ocr"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CheckOCR(context.Background(), []string{"PATH=" + dir + ":relative"}); got != (OCRCheck{}) {
		t.Fatalf("got %+v", got)
	}
}

func TestCheckOCRRunsOnlyVersionWithACleanEnvironment(t *testing.T) {
	out := filepath.Join(t.TempDir(), "seen")
	env := fakeOCR(t, `{ echo "$*"; env; } > `+out+`; echo open-code-review 1.15.2`)
	CheckOCR(context.Background(), env)
	seen, err := os.ReadFile(out) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	s := string(seen)
	if !strings.HasPrefix(s, "version\n") || !strings.Contains(s, "OCR_NO_UPDATE=1\n") || strings.Contains(s, "OPENROUTER") {
		t.Fatalf("seen:\n%s", s)
	}
}

func TestCheckOCRGivesUp(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	// The child keeps the output open: the check still ends.
	got := CheckOCR(ctx, fakeOCR(t, "sleep 600"))
	if !got.Installed || got.Problem == "" || got.Version != "" {
		t.Fatalf("got %+v", got)
	}
}
