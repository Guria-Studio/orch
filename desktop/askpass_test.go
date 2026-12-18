package main

import (
	"bytes"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

const testPrompt = "Enter passphrase for key '/x'"

// fakeOsascript writes a shell script standing in for osascript: it records
// its argv, NUL separated, to the file named by $FAKE_OSASCRIPT_ARGV (a
// directory apart from HOME), then either prints the answer the way
// osascript does (one line) or, with FAKE_OSASCRIPT_CANCEL=1, says what
// osascript says on cancel to stderr and exits 1.
func fakeOsascript(t *testing.T) (path, argvFile string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fake osascript is a shell script")
	}
	dir := t.TempDir()
	path = filepath.Join(dir, "osascript")
	script := `#!/bin/sh
for a in "$@"; do printf '%s\0' "$a"; done > "$FAKE_OSASCRIPT_ARGV"
if [ "$FAKE_OSASCRIPT_CANCEL" = 1 ]; then
  echo "execution error: User canceled. (-128)" >&2
  exit 1
fi
printf '%s\n' 'hunter2 s3cret'
`
	if err := os.WriteFile(path, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	argvFile = filepath.Join(t.TempDir(), "argv")
	t.Setenv("FAKE_OSASCRIPT_ARGV", argvFile)
	return path, argvFile
}

func askpassOn(k string) string {
	if k == "ORCH_ASKPASS" {
		return "1"
	}
	return ""
}

// snapshot lists every path under dir with its size and mode, to tell
// whether anything was written there.
func snapshot(t *testing.T, dir string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b.WriteString(rel + " " + info.Mode().String() + " " + info.ModTime().String())
		if !d.IsDir() {
			b.WriteString(" " + strconv.FormatInt(info.Size(), 10))
		}
		b.WriteString("\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// With ORCH_ASKPASS=1 the prompt reaches osascript as the script's
// argument, never inside the script text; the answer is printed once to
// stdout and nothing is written anywhere else (HOME stays as it was).
func TestAskpassShowsThePromptAsAnArgument(t *testing.T) {
	osa, argvFile := fakeOsascript(t)
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".ssh"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	before := snapshot(t, home)

	var out bytes.Buffer
	code, ok := askpass(askpassOn, []string{testPrompt}, &out, execOsascript(osa))
	if !ok || code != 0 {
		t.Fatalf("askpass = %d, %v; want exit 0", code, ok)
	}
	if got := out.String(); got != "hunter2 s3cret\n" {
		t.Errorf("stdout = %q, want the answer once", got)
	}
	if after := snapshot(t, home); after != before {
		t.Errorf("HOME changed:\nbefore:\n%s\nafter:\n%s", before, after)
	}

	raw, err := os.ReadFile(argvFile)
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Split(strings.TrimSuffix(string(raw), "\x00"), "\x00")
	if len(argv) == 0 || argv[len(argv)-1] != testPrompt {
		t.Fatalf("argv = %q, want the prompt as the last argument", argv)
	}
	script := argv[:len(argv)-1]
	var lines []string
	for i := 0; i < len(script); i += 2 {
		if script[i] != "-e" || i+1 >= len(script) {
			t.Fatalf("argv = %q, want -e <line> pairs before the prompt", argv)
		}
		lines = append(lines, script[i+1])
	}
	text := strings.Join(lines, "\n")
	if strings.Contains(text, "passphrase") || strings.Contains(text, "/x") {
		t.Errorf("the prompt is inside the script text:\n%s", text)
	}
	for _, want := range []string{"on run argv", "item 1 of argv", "with hidden answer"} {
		if !strings.Contains(text, want) {
			t.Errorf("script lacks %q:\n%s", want, text)
		}
	}
}

// A prompt that looks like AppleScript stays an argument.
func TestAskpassPromptIsNeverScript(t *testing.T) {
	const evil = `x" & (do shell script "touch /tmp/pwned") & "`
	var got []string
	run := func(argv []string, _ io.Writer) int { got = argv; return 0 }
	if _, ok := askpass(askpassOn, []string{evil}, io.Discard, run); !ok {
		t.Fatal("the hook did not run")
	}
	if got[len(got)-1] != evil {
		t.Errorf("last argument = %q, want the prompt verbatim", got[len(got)-1])
	}
	for _, a := range got[:len(got)-1] {
		if strings.Contains(a, "do shell script") {
			t.Errorf("the prompt leaked into the script: %q", a)
		}
	}
}

// Cancel exits 1 and prints nothing.
func TestAskpassCancelExits1(t *testing.T) {
	osa, _ := fakeOsascript(t)
	t.Setenv("FAKE_OSASCRIPT_CANCEL", "1")
	var out bytes.Buffer
	code, ok := askpass(askpassOn, []string{testPrompt}, &out, execOsascript(osa))
	if !ok || code != 1 {
		t.Errorf("askpass = %d, %v; want exit 1", code, ok)
	}
	if out.Len() != 0 {
		t.Errorf("stdout = %q after cancel, want nothing", out.String())
	}
}

// Without osascript (not macOS) the helper exits 1: ssh sees a refusal.
func TestAskpassWithoutOsascriptExits1(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "no-osascript")
	if code, ok := askpass(askpassOn, []string{testPrompt}, io.Discard, execOsascript(missing)); !ok || code != 1 {
		t.Errorf("askpass = %d, %v; want exit 1", code, ok)
	}
}

// Without ORCH_ASKPASS=1 the hook returns without running osascript and
// the app starts.
func TestAskpassHook(t *testing.T) {
	for _, v := range []string{"", "0", "true", " 1"} {
		env := func(k string) string {
			if k == "ORCH_ASKPASS" {
				return v
			}
			return ""
		}
		ran := false
		run := func([]string, io.Writer) int { ran = true; return 0 }
		var out bytes.Buffer
		if code, ok := askpass(env, []string{testPrompt}, &out, run); ok {
			t.Errorf("ORCH_ASKPASS=%q: the hook took over (exit %d), want the app to start", v, code)
		}
		if ran {
			t.Errorf("ORCH_ASKPASS=%q: osascript ran", v)
		}
		if out.Len() != 0 {
			t.Errorf("ORCH_ASKPASS=%q: stdout = %q", v, out.String())
		}
	}
}
