package appupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// The checks of docs/arch/008-desktop-auto-update.md, D5. The system's tools
// are named by their full path, so PATH chooses none of them.
const (
	codesignTool = "/usr/bin/codesign"
	spctlTool    = "/usr/sbin/spctl"
	plutilTool   = "/usr/bin/plutil"
	swVersTool   = "/usr/bin/sw_vers"
	// AppID is the bundle identifier an update must be signed as.
	AppID = "us.tryorch.desktop"
)

// The checks an app can fail (VerifyError.Check).
const (
	CheckTeam       = "team"
	CheckSignature  = "signature"
	CheckGatekeeper = "gatekeeper"
	// CheckGatekeeperOff is Gatekeeper's assessments turned off on this Mac:
	// spctl then accepts anything, so nothing is installed. Never a ban.
	CheckGatekeeperOff = "gatekeeper-off"
	CheckVersion       = "version"
	// CheckSystem is a macOS older than the app's LSMinimumSystemVersion.
	CheckSystem = "system"
)

// toolTimeout bounds each tool; a deep check of a large app reads all of it.
var toolTimeout = 2 * time.Minute

// teamForm is an Apple Team ID. It goes inside a code requirement, so nothing
// else may.
var teamForm = regexp.MustCompile(`^[A-Z0-9]{10}$`)

// Runner runs a tool and gives what it printed, stdout and stderr together. A
// tool that is missing or ends with a failure is an error.
type Runner func(ctx context.Context, name string, args ...string) (out []byte, err error)

// Verifier says whether the app at a path may replace the running one with
// version wantVersion. A refusal is a *VerifyError.
type Verifier func(ctx context.Context, app, wantVersion, currentVersion string) error

// VerifyError is a check an app did not pass.
type VerifyError struct {
	Check string
	Err   error
	// Unanswered is a check that said nothing about the app: a tool that was
	// late, missing, killed or failed to run its course, or the running app's
	// team. The app is not installed, and nothing bans it: only a definite
	// refusal does.
	Unanswered bool
	// Needs is the oldest macOS the app runs on, for CheckSystem.
	Needs string
}

func (e *VerifyError) Error() string {
	return "the update failed the " + e.Check + " check: " + e.Err.Error()
}

func (e *VerifyError) Unwrap() error { return e.Err }

// refused reports whether err is name having run and said no: the exit code
// each tool documents for that. Anything else is no answer.
func refused(name string, err error) bool {
	var ran interface {
		error
		ExitCode() int
	}
	if !errors.As(err, &ran) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	switch code := ran.ExitCode(); name {
	case codesignTool:
		return code == 1 || code == 3 // the verification, or the requirement
	case spctlTool:
		return code == 3 // rejected; 1 is spctl's own failure
	case plutilTool:
		return code == 1
	}
	return false
}

// toolError is a tool that did not succeed.
type toolError struct {
	refused bool
	err     error
}

func (e *toolError) Error() string { return e.err.Error() }
func (e *toolError) Unwrap() error { return e.err }

// tool runs one tool within its time. An answer after the time is no answer.
func tool(ctx context.Context, run Runner, name string, args ...string) ([]byte, error) {
	limited, cancel := context.WithTimeout(ctx, toolTimeout)
	defer cancel()
	out, err := run(limited, name, args...)
	if late := limited.Err(); late != nil {
		err = late
	}
	if err != nil {
		return nil, &toolError{
			refused: refused(name, err),
			err:     fmt.Errorf("%s: %w: %.500s", filepath.Base(name), err, strings.TrimSpace(string(out))),
		}
	}
	return out, nil
}

// TeamID is the team that signed app. An unsigned or ad-hoc app has none.
func TeamID(ctx context.Context, run Runner, app string) (string, error) {
	out, err := tool(ctx, run, codesignTool, "-d", "--verbose=2", app)
	if err != nil {
		return "", err
	}
	var teams []string
	for line := range strings.Lines(string(out)) {
		if team, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "TeamIdentifier="); ok {
			teams = append(teams, team)
		}
	}
	if len(teams) != 1 || !teamForm.MatchString(teams[0]) {
		return "", errors.New("the app is signed by no team")
	}
	return teams[0], nil
}

// Requirement is what an update's signature must satisfy: a Developer ID
// certificate of that team (the two fields are Apple's marks of the Developer
// ID authority and of its application certificates), so that no other
// certificate Apple issued to it, a development one say, will do.
func Requirement(team string) string {
	return `anchor apple generic and identifier "` + AppID + `" and certificate leaf[subject.OU] = "` + team + `"` +
		` and certificate 1[field.1.2.840.113635.100.6.2.6] exists and certificate leaf[field.1.2.840.113635.100.6.1.13] exists`
}

// assessed reads what spctl -vv said of an app it accepted: the check that was
// not passed, "" when the app is notarized and Gatekeeper judged it.
func assessed(out []byte) (string, error) {
	notarized := false
	for line := range strings.Lines(string(out)) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "override=") {
			return CheckGatekeeperOff, fmt.Errorf("spctl answered %q: its assessments are overridden on this Mac", line)
		}
		notarized = notarized || line == "source=Notarized Developer ID"
	}
	if !notarized {
		return CheckGatekeeper, fmt.Errorf("spctl did not say the app is notarized: %.500s", out)
	}
	return "", nil
}

// BundleVersion is CFBundleShortVersionString of the app at a path, as a
// release tag.
func BundleVersion(ctx context.Context, run Runner, app string) (string, error) {
	// -o - : without it plutil writes its answer over the file.
	out, err := tool(ctx, run, plutilTool, "-extract", "CFBundleShortVersionString", "raw", "-o", "-",
		filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return "", err
	}
	return "v" + strings.TrimSuffix(string(out), "\n"), nil
}

// versionForm is a macOS version.
var versionForm = regexp.MustCompile(`^[0-9]{1,4}(\.[0-9]{1,4}){0,3}$`)

// older reports whether macOS version have is older than need.
func older(have, need string) bool {
	h, n := strings.Split(have, "."), strings.Split(need, ".")
	for i := range max(len(h), len(n)) {
		var a, b int
		if i < len(h) {
			a, _ = strconv.Atoi(h[i])
		}
		if i < len(n) {
			b, _ = strconv.Atoi(n[i])
		}
		if a != b {
			return a < b
		}
	}
	return false
}

// SystemVersion is this Mac's macOS version.
func SystemVersion(ctx context.Context, run Runner) (string, error) {
	out, err := tool(ctx, run, swVersTool, "-productVersion")
	if err != nil {
		return "", err
	}
	v := strings.TrimSpace(string(out))
	if !versionForm.MatchString(v) {
		return "", fmt.Errorf("sw_vers said %.100q", v)
	}
	return v, nil
}

// minimumSystem is LSMinimumSystemVersion of the app at a path, "" when its
// Info.plist, readable, names none.
func minimumSystem(ctx context.Context, run Runner, app string) (string, error) {
	out, err := tool(ctx, run, plutilTool, "-extract", "LSMinimumSystemVersion", "raw", "-o", "-",
		filepath.Join(app, "Contents", "Info.plist"))
	var ran *toolError
	switch {
	case errors.As(err, &ran) && ran.refused:
		return "", nil
	case err != nil:
		return "", err
	}
	v := strings.TrimSpace(string(out))
	if !versionForm.MatchString(v) {
		return "", fmt.Errorf("LSMinimumSystemVersion is %.100q", v)
	}
	return v, nil
}

// NewVerifier checks a candidate against the app that is running: the team is
// that app's, never anything the candidate says.
func NewVerifier(run Runner, running string) Verifier {
	return func(ctx context.Context, app, wantVersion, currentVersion string) error {
		// The app closing or the person cancelling is no refusal.
		refuse := func(check string, err error) error {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			// A failed tool is a refusal only when it said so; the running
			// app's team says nothing of the candidate.
			var ran *toolError
			unanswered := check == CheckTeam || errors.As(err, &ran) && !ran.refused
			return &VerifyError{Check: check, Err: err, Unanswered: unanswered}
		}
		team, err := TeamID(ctx, run, running)
		if err != nil {
			return refuse(CheckTeam, err)
		}
		info, err := os.Lstat(app)
		if err != nil {
			return &VerifyError{Check: CheckSignature, Err: err, Unanswered: true}
		}
		if !info.IsDir() {
			return refuse(CheckSignature, fmt.Errorf("%s is not a bundle", app))
		}
		if _, err := tool(ctx, run, codesignTool, "--verify", "--deep", "--strict", "-R="+Requirement(team), app); err != nil {
			return refuse(CheckSignature, err)
		}
		said, err := tool(ctx, run, spctlTool, "--assess", "--type", "execute", "-vv", app)
		if err != nil {
			return refuse(CheckGatekeeper, err)
		}
		if check, err := assessed(said); check != "" {
			// spctl did not reject it: nothing to ban.
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return &VerifyError{Check: check, Err: err, Unanswered: true}
		}
		signed, err := BundleVersion(ctx, run, app)
		if err != nil {
			return refuse(CheckVersion, err)
		}
		switch {
		case !canonical(wantVersion) || signed != wantVersion:
			return refuse(CheckVersion, fmt.Errorf("the app says %q, the release %q", signed, wantVersion))
		case !update.IsRelease(currentVersion) || !update.Less(currentVersion, signed):
			return refuse(CheckVersion, fmt.Errorf("%s is not newer than the running %s", signed, currentVersion))
		}
		// No answer here is never a refusal of the build.
		unknown := func(err error) error {
			if cause := context.Cause(ctx); cause != nil {
				return cause
			}
			return &VerifyError{Check: CheckSystem, Err: err, Unanswered: true}
		}
		needs, err := minimumSystem(ctx, run, app)
		if err != nil {
			return unknown(err)
		}
		if needs != "" {
			have, err := SystemVersion(ctx, run)
			if err != nil {
				return unknown(err)
			}
			if older(have, needs) {
				return &VerifyError{Check: CheckSystem, Needs: needs,
					Err: fmt.Errorf("it needs macOS %s, this is %s", needs, have)}
			}
		}
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		return nil
	}
}
