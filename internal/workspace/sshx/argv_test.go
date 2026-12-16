package sshx

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

var updateArgv = flag.Bool("update-argv", false, "rewrite testdata/argv goldens")

// testScript stands for the probe+attach command F5.6 writes: fixed text and
// the install key, nothing else.
const testScript Script = `b="$HOME/.orch/bin/{key}/orch"; if [ -x "$b" ]; then exec "$b" workspace attach --stdio; fi; exit 3`

const testKey = "v0.31.0-darwin-arm64"

// The goldens use fixed absolute paths: they are only text in the argv,
// never touched on disk.
const (
	macCache  = "/Users/me/Library/Caches"
	longCache = "/Users/someone-with-a-rather-long-name/Library/Caches/com.example.vendor.app/deeper"
)

func TestArgvGoldens(t *testing.T) {
	cmd, err := NewCommand(testScript, testKey)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, target string
		opts         ArgvOptions
	}{
		{"devbox", "devbox", ArgvOptions{CacheDir: macCache, UID: 501}},
		{"user-host-port", "me@100.64.0.7:2222", ArgvOptions{CacheDir: macCache, UID: 501}},
		{"long-cache-dir", "devbox", ArgvOptions{CacheDir: longCache, UID: 501}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			args, err := Argv(c.target, cmd, c.opts)
			if err != nil {
				t.Fatalf("Argv(%q): %v", c.target, err)
			}
			got := strings.Join(args, "\n") + "\n"
			golden := filepath.Join("testdata", "argv", c.name+".txt")
			if *updateArgv {
				if err := os.WriteFile(golden, []byte(got), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			want, err := os.ReadFile(golden) // #nosec G304 -- fixed testdata path
			if err != nil {
				t.Fatalf("%v (run with -update-argv to write it)", err)
			}
			if got != string(want) {
				t.Errorf("argv for %q differs from %s:\ngot:\n%s\nwant:\n%s", c.target, golden, got, want)
			}
			for _, a := range args {
				if strings.Contains(a, ".ssh") {
					t.Errorf("argument %q names .ssh", a)
				}
			}
			// The destination is the one argument after "--", and the
			// remote command the last.
			i := indexOf(args, "--")
			if i < 0 || i != len(args)-3 {
				t.Fatalf("\"--\" at %d of %d, want third from the end: %q", i, len(args), args)
			}
			if args[len(args)-1] != cmd.String() {
				t.Errorf("last argument %q, want the command", args[len(args)-1])
			}
		})
	}
}

func indexOf(s []string, v string) int {
	for i, x := range s {
		if x == v {
			return i
		}
	}
	return -1
}

func TestArgvSplitsThePort(t *testing.T) {
	cmd, _ := NewCommand(testScript, testKey)
	args, err := Argv("me@100.64.0.7:2222", cmd, ArgvOptions{CacheDir: macCache, UID: 501})
	if err != nil {
		t.Fatal(err)
	}
	p := indexOf(args, "-p")
	if p < 0 || args[p+1] != "2222" {
		t.Errorf("no -p 2222 in %q", args)
	}
	if d := args[indexOf(args, "--")+1]; d != "me@100.64.0.7" {
		t.Errorf("destination %q, want me@100.64.0.7", d)
	}
	args, _ = Argv("devbox", cmd, ArgvOptions{CacheDir: macCache, UID: 501})
	if indexOf(args, "-p") >= 0 {
		t.Errorf("-p without a port: %q", args)
	}
}

func TestParseTargetAccepts(t *testing.T) {
	cases := []struct{ in, dest, port string }{
		{"devbox", "devbox", ""},
		{"me@100.64.0.7:2222", "me@100.64.0.7", "2222"},
		{"me@host.example.com", "me@host.example.com", ""},
		{"host:22", "host", "22"},
		{"host:65535", "host", "65535"},
		{"me@[fd7a:115c::1]:2222", "me@fd7a:115c::1", "2222"},
		{"[::1]", "::1", ""},
		{"fd7a:115c::1", "fd7a:115c::1", ""},
		{"my_box-2.lan", "my_box-2.lan", ""},
	}
	for _, c := range cases {
		got, err := ParseTarget(c.in)
		if err != nil {
			t.Errorf("ParseTarget(%q): %v", c.in, err)
			continue
		}
		if got.Destination != c.dest || got.Port != c.port {
			t.Errorf("ParseTarget(%q) = %+v, want {%s %s}", c.in, got, c.dest, c.port)
		}
	}
}

func TestParseTargetRefusesInjection(t *testing.T) {
	refused := []string{
		"-oProxyCommand=x",
		"a b",
		"a;b",
		"a$(id)",
		"a`id`",
		"a'b",
		"a\nb",
		"a\x00b",
		"a\"b",
		"a\\b",
		"a\tb",
		"a|b",
		"a&b",
		"a%hb",
		"~/x",
		"",
		"me@-oProxyCommand=x",
		"-me@host",
		"@host",
		"me@",
		"host:",
		"host:0",
		"host:022",
		"host:65536",
		"host:-1",
		"host:22x",
		"[::1",
		"[::1]x",
		"me@[::1]:",
		strings.Repeat("a", 256),
	}
	for _, bad := range refused {
		_, err := ParseTarget(bad)
		code, params := workspace.CodeOf(err)
		if code != "remote.bad_target" || params["target"] != bad {
			t.Errorf("ParseTarget(%q) err = %v (code %q, params %v), want remote.bad_target {target}", bad, err, code, params)
		}
		cmd, _ := NewCommand(testScript, testKey)
		if args, err := Argv(bad, cmd, ArgvOptions{CacheDir: macCache, UID: 501}); err == nil {
			t.Errorf("Argv(%q) = %q, want a refusal", bad, args)
		}
	}
}

func TestInstallKey(t *testing.T) {
	for _, ok := range []string{testKey, "a", "v1.2.3+dirty_x-y", strings.Repeat("k", MaxInstallKey)} {
		if err := ValidInstallKey(ok); err != nil {
			t.Errorf("ValidInstallKey(%q): %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a/b", "../x", ".", "..", strings.Repeat("k", MaxInstallKey+1), "a b", "a;b", "a$b", "a`b`", "a'b", "a\nb", "a\x00b"} {
		if err := ValidInstallKey(bad); err == nil {
			t.Errorf("ValidInstallKey(%q) = nil, want a refusal", bad)
		}
		if _, err := NewCommand(testScript, bad); err == nil {
			t.Errorf("NewCommand with key %q succeeded", bad)
		}
	}
}

func TestNewCommandPutsOnlyTheKey(t *testing.T) {
	cmd, err := NewCommand(testScript, testKey)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(testScript), KeyPlaceholder, testKey)
	if cmd.String() != want {
		t.Errorf("command %q, want %q", cmd.String(), want)
	}
	if _, err := NewCommand("", testKey); err == nil {
		t.Error("an empty Script was accepted")
	}
	if _, err := Argv("devbox", Command{}, ArgvOptions{CacheDir: macCache}); err == nil {
		t.Error("Argv took a zero Command")
	}
}

func TestControlPath(t *testing.T) {
	dir, p := ControlPath(macCache, 501)
	if dir != macCache+"/orch/ssh" || p != dir+"/%C" {
		t.Errorf("ControlPath(%q) = %q, %q", macCache, dir, p)
	}
	fallback := "/tmp/orch-501"
	for _, cache := range []string{
		longCache,
		"",
		"relative/cache",
		"/Users/me/.ssh",
		"/Users/me/.ssh/cache",
		"/Users/me/My Caches",
		"/Users/me/%h",
		"/Users/me/~x",
		"/Users/me/a\"b",
	} {
		dir, p := ControlPath(cache, 501)
		if dir != fallback || p != fallback+"/%C" {
			t.Errorf("ControlPath(%q) = %q, %q, want the %s fallback", cache, dir, p, fallback)
		}
	}
	// The length limit counts %C expanded to its 40 hex characters.
	edge := "/" + strings.Repeat("c", MaxControlPath-1-controlHashLen-len("/orch/ssh")-1)
	if dir, _ := ControlPath(edge, 1); dir == "/tmp/orch-1" {
		t.Errorf("ControlPath(%d-byte dir) fell back, want it kept", len(edge))
	}
	if dir, _ := ControlPath(edge+"c", 1); dir != "/tmp/orch-1" {
		t.Errorf("ControlPath one byte past the limit = %q, want the fallback", dir)
	}
}
