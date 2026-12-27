package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeShell(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-shell")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil { // #nosec G306 -- a test shell that must run
		t.Fatal(err)
	}
	return p
}

// A login shell whose profile sets PATH=/x:/y gives a PATH that starts with
// current, then /x:/y, then what was inherited.
func TestProbeEnvPutsCurrentFirstThenTheLoginPath(t *testing.T) {
	home := t.TempDir()
	sh := fakeShell(t, "printf 'Welcome!\\n"+PathMarker+"/x:/y'\n")
	env := ProbeEnv(ProbeOptions{Home: home, Shell: sh, Environ: []string{"PATH=/usr/bin", "HOME=" + home}})
	cur := filepath.Join(home, ".orch", "bin", "current")
	if got, want := envValue(env, "PATH"), cur+":/x:/y:/usr/bin"; got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
	if got := envValue(env, "ORCH_BIN"); got != filepath.Join(cur, "orch") {
		t.Errorf("ORCH_BIN = %q", got)
	}
	if envValue(env, "HOME") != home {
		t.Error("the rest of the environment was dropped")
	}
}

// A shell that hangs past the injected deadline, or fails, falls back to the
// inherited PATH (current still first).
func TestProbeEnvFallsBackWhenTheShellHangsOrFails(t *testing.T) {
	home := t.TempDir()
	cur := CurrentDir(home)
	hang := fakeShell(t, "exec sleep 30\n")
	start := time.Now()
	env := ProbeEnv(ProbeOptions{Home: home, Shell: hang, Environ: []string{"PATH=/usr/bin"}, Timeout: 50 * time.Millisecond})
	if time.Since(start) > 10*time.Second {
		t.Errorf("the probe outlived its deadline: %v", time.Since(start))
	}
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH after a hang = %q, want %q", got, want)
	}
	env = ProbeEnv(ProbeOptions{Home: home, Shell: filepath.Join(t.TempDir(), "missing"), Environ: []string{"PATH=/usr/bin"}})
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH after a missing shell = %q, want %q", got, want)
	}
}

// An inherited ORCH_BIN and a current entry already on PATH do not pile up.
func TestProbeEnvDeduplicates(t *testing.T) {
	home := t.TempDir()
	cur := CurrentDir(home)
	env := ProbeEnv(ProbeOptions{Home: home, Shell: filepath.Join(t.TempDir(), "missing"),
		Environ: []string{"ORCH_BIN=/old/orch", "PATH=/usr/bin:" + cur}})
	if n := strings.Count(strings.Join(env, "\n"), "ORCH_BIN="); n != 1 {
		t.Errorf("ORCH_BIN appears %d times", n)
	}
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
}

// loginShellSetting is a fake login shell that runs the probe's command with
// /bin/sh after its profile ran the lines in profile.
func loginShellSetting(t *testing.T, profile string) string {
	return fakeShell(t, profile+"\nfor a; do cmd=$a; done\nexec /bin/sh -c \"$cmd\"\n")
}

func localeOf(env []string) map[string][]string {
	got := map[string][]string{}
	for _, kv := range env {
		if k, v, ok := strings.Cut(kv, "="); ok && (k == "LANG" || strings.HasPrefix(k, "LC_")) {
			got[k] = append(got[k], v)
		}
	}
	return got
}

// #817: a daemon started by an ssh that forwarded LC_ALL=C and the Mac's
// LANG gives its terminals the login shell's locale, not the inherited one.
func TestProbeEnvTakesTheLocaleFromTheLoginShell(t *testing.T) {
	home := t.TempDir()
	sh := loginShellSetting(t, "LANG=en_US.UTF-8; export LANG")
	env := ProbeEnv(ProbeOptions{Home: home, Shell: sh,
		Environ: []string{"PATH=/usr/bin:/bin", "HOME=" + home, "LC_ALL=C", "LANG=fr_FR.UTF-8"}})
	got := localeOf(env)
	if len(got) != 1 || len(got["LANG"]) != 1 || got["LANG"][0] != "en_US.UTF-8" {
		t.Errorf("the terminals' locale = %v, want only LANG=en_US.UTF-8 from the login shell", got)
	}
}

// A profile that sets nothing reports what it was given, but for LC_ALL,
// which the probe never passes on; a profile that sets LC_ALL itself keeps
// it.
func TestProbeEnvDropsAnInheritedLCALL(t *testing.T) {
	home := t.TempDir()
	inherited := []string{"PATH=/usr/bin:/bin", "LC_ALL=C", "LANG=C.UTF-8", "LC_CTYPE=C.UTF-8"}
	env := ProbeEnv(ProbeOptions{Home: home, Shell: loginShellSetting(t, ":"), Environ: inherited})
	got := localeOf(env)
	if len(got) != 2 || got["LANG"][0] != "C.UTF-8" || got["LC_CTYPE"][0] != "C.UTF-8" {
		t.Errorf("the terminals' locale = %v, want LANG and LC_CTYPE C.UTF-8 and no LC_ALL", got)
	}
	env = ProbeEnv(ProbeOptions{Home: home, Shell: loginShellSetting(t, "LC_ALL=en_GB.UTF-8; export LC_ALL"), Environ: inherited})
	if got := localeOf(env)["LC_ALL"]; len(got) != 1 || got[0] != "en_GB.UTF-8" {
		t.Errorf("LC_ALL = %v, want the profile's en_GB.UTF-8", got)
	}
}

// A shell that fails, or prints its PATH but no environment, leaves the
// inherited locale without LC_ALL.
func TestProbeEnvWithoutTheLoginLocaleDropsLCALL(t *testing.T) {
	home := t.TempDir()
	inherited := []string{"PATH=/usr/bin", "LC_ALL=C", "LANG=C.UTF-8"}
	for name, sh := range map[string]string{
		"missing":   filepath.Join(t.TempDir(), "missing"),
		"path only": fakeShell(t, "printf '"+PathMarker+"/x'\n"),
	} {
		got := localeOf(ProbeEnv(ProbeOptions{Home: home, Shell: sh, Environ: inherited}))
		if len(got) != 1 || got["LANG"][0] != "C.UTF-8" {
			t.Errorf("%s: the terminals' locale = %v, want LANG=C.UTF-8 alone", name, got)
		}
	}
}

// The app takes the PATH of the login shell and its DO_NOT_TRACK, nothing
// else, and never a weaker one than it has.
func TestAdoptLoginShell(t *testing.T) {
	printing := func(env string) string {
		return fakeShell(t, "printf '"+PathMarker+"/login/bin\\n"+EnvMarker+"\\nOTHER=x\\n"+env+"'\n")
	}
	for name, tc := range map[string]struct {
		shell string
		had   string // "-": not set
		want  string
	}{
		"exported":        {shell: printing("DO_NOT_TRACK=1\\n"), had: "-", want: "1"},
		"set to nothing":  {shell: printing("DO_NOT_TRACK=\\n"), had: "-", want: ""},
		"over an opt in":  {shell: printing("DO_NOT_TRACK=1\\n"), had: "0", want: "1"},
		"an opt in":       {shell: printing("DO_NOT_TRACK=0\\n"), had: "-", want: "-"},
		"never weakened":  {shell: printing("DO_NOT_TRACK=0\\n"), had: "1", want: "1"},
		"not exported":    {shell: printing(""), had: "-", want: "-"},
		"a failing shell": {shell: filepath.Join(t.TempDir(), "missing"), had: "-", want: "-"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", "/usr/bin")
			t.Setenv("OTHER", "")
			t.Setenv("DO_NOT_TRACK", tc.had)
			if tc.had == "-" {
				if err := os.Unsetenv("DO_NOT_TRACK"); err != nil {
					t.Fatal(err)
				}
			}
			AdoptLoginShell(tc.shell, ProbeTimeout)
			got, set := os.LookupEnv("DO_NOT_TRACK")
			if !set {
				got = "-"
			}
			if got != tc.want || os.Getenv("OTHER") != "" {
				t.Errorf("DO_NOT_TRACK %q, want %q; OTHER %q", got, tc.want, os.Getenv("OTHER"))
			}
			if name != "a failing shell" && os.Getenv("PATH") != "/login/bin:/usr/bin" {
				t.Errorf("PATH %q", os.Getenv("PATH"))
			}
		})
	}
}
