package appupdate

import (
	"context"
	"errors"
	"fmt"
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

// What macOS 26 answers about a notarized Developer ID app (codesign -dv
// --verbose=2 and spctl --assess -vv of an installed orch).
const (
	codesignAbout = `Executable=%s/Contents/MacOS/orch
Identifier=us.tryorch.desktop
Format=app bundle with Mach-O universal (x86_64 arm64)
CodeDirectory v=20500 size=98846 flags=0x10000(runtime) hashes=3082+3 location=embedded
Signature size=9053
Authority=Developer ID Application: Someone (%s)
Authority=Developer ID Certification Authority
Authority=Apple Root CA
Timestamp=26 Dec 2026 at 19:38:46
Notarization Ticket=stapled
Info.plist entries=13
TeamIdentifier=%s
Runtime Version=26.5.0
Sealed Resources version=2 rules=13 files=9
Internal requirements count=1 size=180
`
	spctlAccepts = `%s: accepted
source=Notarized Developer ID
origin=Developer ID Application: Someone (ABCDE12345)
`
)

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
	// spctl replaces what an accepting spctl prints.
	spctl string
	// system is the macOS version and needs the app's minimum.
	system, needs string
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
		if args[1] == "LSMinimumSystemVersion" {
			return "minimum"
		}
		return "version"
	case "sw_vers":
		return "system"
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
		return fmt.Appendf(nil, codesignAbout, args[len(args)-1], f.team, f.team), nil
	case "gatekeeper":
		if f.spctl != "" {
			return []byte(f.spctl), nil
		}
		return fmt.Appendf(nil, spctlAccepts, args[len(args)-1]), nil
	case "version":
		return []byte(f.version + "\n"), nil
	case "minimum":
		return []byte(f.needs + "\n"), nil
	case "system":
		return []byte(f.system + "\n"), nil
	}
	return nil, nil
}

func goodTools() *tools {
	return &tools{team: testTeam, version: "0.31.0", system: "26.5.2", needs: "12.0.0"}
}

func candidate(t *testing.T) string {
	t.Helper()
	return mkdir(t, filepath.Join(t.TempDir(), AppName))
}

func TestTrustGoodRunsTheChecks(t *testing.T) {
	f, app := goodTools(), candidate(t)
	if err := NewVerifier(f.run, "/running/orch.app")(context.Background(), app, "v0.31.0", "v0.30.0"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"/usr/bin/codesign", "-d", "--verbose=2", "/running/orch.app"},
		{"/usr/bin/codesign", "--verify", "--deep", "--strict",
			`-R=anchor apple generic and identifier "us.tryorch.desktop" and certificate leaf[subject.OU] = "ABCDE12345"` +
				` and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists`, app},
		{"/usr/sbin/spctl", "--assess", "--type", "execute", "-vv", app},
		{"/usr/bin/plutil", "-extract", "CFBundleShortVersionString", "raw", "-o", "-", app + "/Contents/Info.plist"},
		{"/usr/bin/plutil", "-extract", "LSMinimumSystemVersion", "raw", "-o", "-", app + "/Contents/Info.plist"},
		{"/usr/bin/sw_vers", "-productVersion"},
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
		toolTimeout = time.Minute
		if f.hang != "" {
			toolTimeout = 50 * time.Millisecond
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
// A release may raise the oldest macOS it runs on: an older Mac installs
// nothing it could not open.
func TestTrustMinimumSystem(t *testing.T) {
	for name, c := range map[string]struct {
		needs, system string
		minimum       error
		old           bool
		unanswered    bool
	}{
		"older major":          {needs: "14.0", system: "13.6.7", old: true},
		"older minor":          {needs: "14.4", system: "14.3", old: true},
		"older patch":          {needs: "14.4.1", system: "14.4", old: true},
		"the same":             {needs: "14.0", system: "14"},
		"newer":                {needs: "12.0.0", system: "26.5"},
		"nine is before ten":   {needs: "10.15", system: "9.0", old: true},
		"no minimum":           {minimum: exit(1), system: "13.0"},
		"minimum unreadable":   {minimum: exit(2), system: "13.0", unanswered: true},
		"a minimum of nothing": {needs: "soon", system: "13.0", unanswered: true},
		"no system version":    {needs: "12.0", system: "", unanswered: true},
	} {
		f := goodTools()
		f.needs, f.system = c.needs, c.system
		if c.minimum != nil {
			f.fail = map[string]error{"minimum": c.minimum}
		}
		err := NewVerifier(f.run, "/running/orch.app")(context.Background(), candidate(t), "v0.31.0", "v0.30.0")
		var v *VerifyError
		switch {
		case !c.old && !c.unanswered:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case !errors.As(err, &v) || v.Check != CheckSystem || v.Unanswered != c.unanswered:
			t.Errorf("%s: %v (%+v)", name, err, v)
		case c.old && v.Needs != c.needs:
			t.Errorf("%s: needs %q", name, v.Needs)
		}
	}
}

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
		// Short only where a tool is to run out of time: elsewhere a loaded
		// machine must not turn an answer into none.
		toolTimeout = time.Minute
		if f.hang != "" {
			toolTimeout = 50 * time.Millisecond
		}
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

// spctl ending 0 is not enough: only its "Notarized Developer ID", and never an
// override, which is all it says when the person turned assessments off. That
// bans nothing, and is told apart for Settings.
func TestTrustGatekeeperAnswer(t *testing.T) {
	const app = "/a/orch.app: accepted\n"
	for name, c := range map[string]struct{ answer, check string }{
		"assessments off":       {app + "source=Notarized Developer ID\noverride=security disabled\n", "gatekeeper-off"},
		"assessments off, bare": {app + "override=security disabled\n", "gatekeeper-off"},
		"not notarized":         {app + "source=Developer ID\n", "gatekeeper"},
		"a person's exception":  {app + "source=Explicit rule\n", "gatekeeper"},
		"says nothing":          {app, "gatekeeper"},
		"in the path":           {"/x source=Notarized Developer ID: accepted\n", "gatekeeper"},
	} {
		f := goodTools()
		f.spctl = c.answer
		err := NewVerifier(f.run, "/r")(context.Background(), candidate(t), "v0.31.0", "v0.30.0")
		var v *VerifyError
		if !errors.As(err, &v) || v.Check != c.check || !v.Unanswered {
			t.Errorf("%s: %v, want the %s check, banning nothing", name, err, c.check)
		}
	}
}
