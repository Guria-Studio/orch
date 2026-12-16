package sshx

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

const fixtureHost = "build.example.invalid"

// fixtureCodes is every file under testdata/stderr and the one code it must
// give with exit status 255. A file missing from the map fails the test, so a
// new capture cannot sit there unasserted.
var fixtureCodes = map[string]string{ // #nosec G101 -- fixture file names and error codes, not credentials
	"auth_refused.OpenSSH_9.9p2.txt":          "ssh.auth_refused",
	"auth_refused_password.OpenSSH_9.9p2.txt": "ssh.auth_refused",
	"host_key_unknown.OpenSSH_9.9p2.txt":      "ssh.host_key_unknown",
	"host_key_changed.OpenSSH_9.9p2.txt":      "ssh.host_key_changed",
	"dns.OpenSSH_9.9p2.txt":                   "ssh.dns",
	"unreachable_refused.OpenSSH_9.9p2.txt":   "ssh.unreachable",
	"unreachable_no_route.OpenSSH_9.9p2.txt":  "ssh.unreachable",
	"unreachable_network.OpenSSH_9.9p2.txt":   "ssh.unreachable",
	"timeout_connect.OpenSSH_9.9p2.txt":       "ssh.timeout",
	"timeout_banner.OpenSSH_9.9p2.txt":        "ssh.timeout",
	"unknown_reset.OpenSSH_9.9p2.txt":         "ssh.failed",
}

const tailscaleFixture = "tailscale_check.OpenSSH_9.9p2.txt"

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "stderr", name)) // #nosec G304 -- fixed testdata path
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func codedOf(t *testing.T, err error) *workspace.Coded {
	t.Helper()
	var c *workspace.Coded
	if !errors.As(err, &c) {
		t.Fatalf("err = %v (%T), want a *workspace.Coded", err, err)
	}
	return c
}

// Each fixture maps to its own code and no other: the file's code comes out,
// and no other rule matches its bytes on its own (so the order of the rules
// is not what makes the answer right).
func TestClassifyFixtures(t *testing.T) {
	entries, err := os.ReadDir(filepath.Join("testdata", "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, e := range entries {
		name := e.Name()
		if !strings.HasSuffix(name, ".txt") || name == tailscaleFixture {
			continue
		}
		want, ok := fixtureCodes[name]
		if !ok {
			t.Errorf("%s: no expected code in fixtureCodes", name)
			continue
		}
		if !strings.Contains(name, ".OpenSSH_") {
			t.Errorf("%s: the file name does not carry the OpenSSH version", name)
		}
		seen++
		t.Run(name, func(t *testing.T) {
			stderr := readFixture(t, name)
			url, err := Classify(255, stderr, fixtureHost)
			if url != "" {
				t.Errorf("url = %q, want none", url)
			}
			c := codedOf(t, err)
			if c.Code != want {
				t.Fatalf("code = %q (%s), want %q", c.Code, c.Error(), want)
			}
			var matched []string
			for _, r := range rules {
				if r.re.Match(stderr) {
					matched = append(matched, r.code)
				}
			}
			if want == "ssh.failed" {
				if len(matched) != 0 {
					t.Errorf("rules %v match an unclassified capture", matched)
				}
				return
			}
			if len(matched) != 1 || matched[0] != want {
				t.Errorf("rules matching = %v, want only %s", matched, want)
			}
			if c.Params["host"] != fixtureHost {
				t.Errorf("params = %v, want host %s", c.Params, fixtureHost)
			}
			if !strings.Contains(c.Error(), fixtureHost) {
				t.Errorf("text %q does not name the host", c.Error())
			}
		})
	}
	if seen != len(fixtureCodes) {
		t.Errorf("read %d fixtures, fixtureCodes names %d", seen, len(fixtureCodes))
	}
}

func TestClassifyUnknownGivesLastLine(t *testing.T) {
	_, err := Classify(255, readFixture(t, "unknown_reset.OpenSSH_9.9p2.txt"), fixtureHost)
	c := codedOf(t, err)
	if c.Code != "ssh.failed" {
		t.Fatalf("code = %q, want ssh.failed", c.Code)
	}
	if got, want := c.Params["detail"], "Connection reset by 203.0.113.7 port 22"; got != want {
		t.Errorf("detail = %q, want %q", got, want)
	}
	if strings.Contains(c.Params["detail"], "kex_exchange_identification") {
		t.Error("detail carries more than the last line")
	}
}

func TestClassifyDetailNeverCarriesMoreThanTheLastLine(t *testing.T) {
	cases := []struct {
		name, stderr, want string
	}{
		{"trailing blank lines", "first\nsecond\n\n  \n", "second"},
		{"carriage returns and escapes", "a\r\n\x1b[31mlast\x1b[0m\r\n", "[31mlast[0m"},
		{"empty", "", ""},
		{"prompt with an answer after it", "Enter passphrase for key '/Users/USER/.ssh/id_ed25519': hunter2\n", "Enter passphrase for key '/Users/USER/.ssh/id_ed25519':"},
		{"password prompt", "deploy@host's password: s3cret\n", "deploy@host's password:"},
		{"capped", strings.Repeat("é", 400), strings.Repeat("é", detailCap/2) + "…"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := Classify(255, []byte(tc.stderr), fixtureHost)
			c := codedOf(t, err)
			if c.Code != "ssh.failed" {
				t.Fatalf("code = %q, want ssh.failed", c.Code)
			}
			if got := c.Params["detail"]; got != tc.want {
				t.Errorf("detail = %q, want %q", got, tc.want)
			}
			for _, secret := range []string{"hunter2", "s3cret"} {
				if strings.Contains(c.Error(), secret) || strings.Contains(c.Params["detail"], secret) {
					t.Errorf("a prompt's answer %q leaked", secret)
				}
			}
		})
	}
}

func TestClassifyTailscaleYieldsURL(t *testing.T) {
	const want = "https://login.tailscale.com/a/l1a2b3c4d5e6f7"
	stderr := readFixture(t, tailscaleFixture)
	url, err := Classify(0, stderr, fixtureHost)
	if err != nil {
		t.Errorf("err = %v, want none", err)
	}
	if url != want {
		t.Errorf("url = %q, want %q", url, want)
	}
	lines := strings.Split(string(stderr), "\n")
	if got := ApprovalURL(lines[1]); got != want {
		t.Errorf("ApprovalURL(%q) = %q, want %q", lines[1], got, want)
	}
	if got := ApprovalURL(lines[0]); got != "" {
		t.Errorf("ApprovalURL(%q) = %q, want none", lines[0], got)
	}
}

func TestApprovalURLRefusesWhatIsNotHTTPS(t *testing.T) {
	for _, line := range []string{
		"# To authenticate, visit: http://login.tailscale.com/a/x",
		"# To authenticate, visit: https://",
		"# To authenticate, visit: https://user:pw@login.tailscale.com/a/x",
		"# To authenticate, visit: javascript:alert(1)",
	} {
		if got := ApprovalURL(line); got != "" {
			t.Errorf("ApprovalURL(%q) = %q, want none", line, got)
		}
	}
}

// An exit status other than 255 is the remote command's, not ssh's: no error,
// whatever stderr says.
func TestClassifyOtherStatusIsNotAnSSHFailure(t *testing.T) {
	for name := range fixtureCodes {
		stderr := readFixture(t, name)
		for _, status := range []int{0, 1, 2, 127, 254} {
			url, err := Classify(status, stderr, fixtureHost)
			if err != nil || url != "" {
				t.Errorf("%s, status %d: url %q, err %v; want neither", name, status, url, err)
			}
		}
	}
}
