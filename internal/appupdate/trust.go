package appupdate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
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
	// AppID is the bundle identifier an update must be signed as.
	AppID = "us.tryorch.desktop"
)

// The checks an app can fail (VerifyError.Check).
const (
	CheckTeam       = "team"
	CheckSignature  = "signature"
	CheckGatekeeper = "gatekeeper"
	CheckVersion    = "version"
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

// Requirement is what an update's signature must satisfy.
func Requirement(team string) string {
	return `anchor apple generic and identifier "` + AppID + `" and certificate leaf[subject.OU] = "` + team + `"`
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
		if _, err := tool(ctx, run, spctlTool, "--assess", "--type", "execute", app); err != nil {
			return refuse(CheckGatekeeper, err)
		}
		// -o - : without it plutil writes its answer over the file.
		out, err := tool(ctx, run, plutilTool, "-extract", "CFBundleShortVersionString", "raw", "-o", "-",
			filepath.Join(app, "Contents", "Info.plist"))
		if err != nil {
			return refuse(CheckVersion, err)
		}
		signed := "v" + strings.TrimSuffix(string(out), "\n")
		switch {
		case !canonical(wantVersion) || signed != wantVersion:
			return refuse(CheckVersion, fmt.Errorf("the app says %q, the release %q", signed, wantVersion))
		case !update.IsRelease(currentVersion) || !update.Less(currentVersion, signed):
			return refuse(CheckVersion, fmt.Errorf("%s is not newer than the running %s", signed, currentVersion))
		}
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		return nil
	}
}
