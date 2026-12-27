package appupdate

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const testTeam = "ABCDE12345"

// tools is a fake of the system's: what each step prints, or how it fails.
type tools struct {
	calls   [][]string
	team    string
	version string
	fail    map[string]error
	hang    string
}

func step(name string, args []string) string {
	switch filepath.Base(name) {
	case "codesign":
		if args[0] == "-d" {
			return "team"
		}
		return "signature"
	case "spctl":
		return "gatekeeper"
	case "plutil":
		return "version"
	}
	return name
}

func (f *tools) run(ctx context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, append([]string{name}, args...))
	s := step(name, args)
	if f.hang == s {
		<-ctx.Done()
		return nil, nil // a tool that answers late has not answered
	}
	if err := f.fail[s]; err != nil {
		return nil, err
	}
	switch s {
	case "team":
		return []byte("Executable=/x\nIdentifier=us.tryorch.desktop\nTeamIdentifier=" + f.team + "\n"), nil
	case "version":
		return []byte(f.version + "\n"), nil
	}
	return nil, nil
}

func goodTools() *tools { return &tools{team: testTeam, version: "0.31.0"} }

func candidate(t *testing.T) string {
	t.Helper()
	return mkdir(t, filepath.Join(t.TempDir(), AppName))
}

func TestTrustGoodRunsTheFourChecks(t *testing.T) {
	f, app := goodTools(), candidate(t)
	if err := NewVerifier(f.run, "/running/orch.app")(context.Background(), app, "v0.31.0", "v0.30.0"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"/usr/bin/codesign", "-d", "--verbose=2", "/running/orch.app"},
		{"/usr/bin/codesign", "--verify", "--deep", "--strict",
			`-R=anchor apple generic and identifier "us.tryorch.desktop" and certificate leaf[subject.OU] = "ABCDE12345"`, app},
		{"/usr/sbin/spctl", "--assess", "--type", "execute", app},
		{"/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", app + "/Contents/Info.plist"},
	}
	if !slices.EqualFunc(f.calls, want, slices.Equal) {
		t.Errorf("ran %q", f.calls)
	}
}

func TestTrustRefuses(t *testing.T) {
	defer func(d time.Duration) { toolTimeout = d }(toolTimeout)
	toolTimeout = 50 * time.Millisecond
	type setup = func(*tools)
	cases := map[string]struct {
		set           setup
		want, current string
		check         string
	}{
		"ad hoc":           {set: func(f *tools) { f.team = "not set" }, check: "team"},
		"no team line":     {set: func(f *tools) { f.team = "" }, check: "team"},
		"a team that asks": {set: func(f *tools) { f.team = `X" or anchor` }, check: "team"},
		"same version":     {set: func(f *tools) { f.version = "0.30.0" }, want: "v0.30.0", check: "version"},
		"older version":    {set: func(f *tools) { f.version = "0.29.0" }, want: "v0.29.0", check: "version"},
		"not the manifest": {set: func(f *tools) { f.version = "0.32.0" }, check: "version"},
		"no version":       {set: func(f *tools) { f.version = "" }, check: "version"},
		"two lines":        {set: func(f *tools) { f.version = "0.31.0\n0.31.0" }, check: "version"},
		"dev running":      {current: "dev", check: "version"},
	}
	for _, s := range []string{"team", "signature", "gatekeeper", "version"} {
		cases[s+" fails"] = struct {
			set           setup
			want, current string
			check         string
		}{set: func(f *tools) { f.fail = map[string]error{s: errors.New("exit 1 or not found")} }, check: s}
		cases[s+" hangs"] = struct {
			set           setup
			want, current string
			check         string
		}{set: func(f *tools) { f.hang = s }, check: s}
	}
	for name, c := range cases {
		f := goodTools()
		if c.set != nil {
			c.set(f)
		}
		if c.want == "" {
			c.want = "v0.31.0"
		}
		if c.current == "" {
			c.current = "v0.30.0"
		}
		err := NewVerifier(f.run, "/running/orch.app")(context.Background(), candidate(t), c.want, c.current)
		var v *VerifyError
		if !errors.As(err, &v) || v.Check != c.check || Reason(err) != c.check {
			t.Errorf("%s: %v, want the %s check", name, err, c.check)
		}
	}
}

// A link in the candidate's place is not looked through.
func TestTrustRefusesALink(t *testing.T) {
	link := filepath.Join(t.TempDir(), AppName)
	if err := os.Symlink(candidate(t), link); err != nil {
		t.Fatal(err)
	}
	err := NewVerifier(goodTools().run, "/r")(context.Background(), link, "v0.31.0", "v0.30.0")
	if Reason(err) != "signature" || !strings.Contains(err.Error(), "not a bundle") {
		t.Errorf("a link: %v", err)
	}
}

// Cancelling is not a refusal, which would ban the build for good.
func TestTrustCancelledIsNoRefusal(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	f := goodTools()
	run := func(c context.Context, name string, args ...string) ([]byte, error) {
		if step(name, args) == "gatekeeper" {
			cancel(ErrCancelled)
		}
		return f.run(c, name, args...)
	}
	err := NewVerifier(run, "/r")(ctx, candidate(t), "v0.31.0", "v0.30.0")
	var v *VerifyError
	if !errors.Is(err, ErrCancelled) || errors.As(err, &v) {
		t.Errorf("cancelled: %v", err)
	}
}
