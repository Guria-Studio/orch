package appupdate

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const testTeam = "ABCDE12345"

// exit is a tool that ran and ended with a code, as *exec.ExitError says it.
type exit int

func (e exit) Error() string { return "exit status " + strconv.Itoa(int(e)) }
func (e exit) ExitCode() int { return int(e) }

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
	// The exit code each tool refuses with.
	for s, code := range map[string]exit{"signature": 3, "gatekeeper": 3, "version": 1} {
		cases[s+" fails"] = struct {
			set           setup
			want, current string
			check         string
		}{set: func(f *tools) { f.fail = map[string]error{s: code} }, check: s}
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

// A tool that gave no answer refuses nothing: the app is not installed, and
// the build is tried again, not banned. Only a definite refusal is final.
func TestTrustNoAnswerIsNotARefusal(t *testing.T) {
	defer func(d time.Duration) { toolTimeout = d }(toolTimeout)
	toolTimeout = 50 * time.Millisecond
	type c struct {
		check string
		set   func(*tools)
		final bool
	}
	cases := map[string]c{
		"the app is signed by no team": {"team", func(f *tools) { f.team = "not set" }, false},
		"the team cannot be read":      {"team", func(f *tools) { f.fail = map[string]error{"team": exit(1)} }, false},
		"codesign verify fails":        {"signature", func(f *tools) { f.fail = map[string]error{"signature": exit(1)} }, true},
		"codesign requirement":         {"signature", func(f *tools) { f.fail = map[string]error{"signature": exit(3)} }, true},
		"codesign usage":               {"signature", func(f *tools) { f.fail = map[string]error{"signature": exit(2)} }, false},
		"spctl rejects":                {"gatekeeper", func(f *tools) { f.fail = map[string]error{"gatekeeper": exit(3)} }, true},
		"spctl itself fails":           {"gatekeeper", func(f *tools) { f.fail = map[string]error{"gatekeeper": exit(1)} }, false},
		"plutil refuses":               {"version", func(f *tools) { f.fail = map[string]error{"version": exit(1)} }, true},
		"another version":              {"version", func(f *tools) { f.version = "0.32.0" }, true},
	}
	for _, s := range []string{"signature", "gatekeeper", "version"} {
		cases[s+" hangs"] = c{s, func(f *tools) { f.hang = s }, false}
		cases[s+" is missing"] = c{s, func(f *tools) { f.fail = map[string]error{s: exec.ErrNotFound} }, false}
		cases[s+" is killed"] = c{s, func(f *tools) { f.fail = map[string]error{s: exit(-1)} }, false}
	}
	m := release("v0.31.0", "aa")
	for name, c := range cases {
		f := goodTools()
		c.set(f)
		err := NewVerifier(f.run, "/r")(context.Background(), candidate(t), "v0.31.0", "v0.30.0")
		if Reason(err) != c.check {
			t.Errorf("%s: %v, want the %s check", name, err, c.check)
			continue
		}
		st := State{CheckedAt: checked}
		Record(&st, "aa", err, checked.Add(time.Minute))
		if final := st.Builds["aa"].Refused != ""; final != c.final {
			t.Errorf("%s: banned = %v, want %v (%+v)", name, final, c.final, st.Builds["aa"])
		}
		if c.final {
			continue
		}
		next := checked.Add(24 * time.Hour)
		if got, want := decide(nil, m, st, next.Add(-time.Second)), (Decision{Action: ActionWait, Reason: c.check}); got != want {
			t.Errorf("%s: before the next check %+v, want %+v", name, got, want)
		}
		if got := decide(nil, m, st, next); got.Action != ActionDownload {
			t.Errorf("%s: at the next check %+v", name, got)
		}
		// Bounded: after three the automatic tries end, and the person's
		// button still downloads it.
		for range 2 {
			Record(&st, "aa", err, checked.Add(time.Minute))
		}
		later := checked.Add(100 * 24 * time.Hour)
		if got, want := decide(nil, m, st, later), (Decision{Action: ActionNone, Reason: c.check}); got != want {
			t.Errorf("%s: after three %+v, want %+v", name, got, want)
		}
		if got := decide(func(p *Policy) { p.Asked = true }, m, st, later); got.Action != ActionDownload {
			t.Errorf("%s: asked, after three %+v", name, got)
		}
	}
}
