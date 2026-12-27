package appupdate

import "context"

// Runner runs a tool and gives what it printed, stdout and stderr together. A
// tool that is missing or ends with a failure is an error.
type Runner func(ctx context.Context, name string, args ...string) (out []byte, err error)

// Verifier says whether the app at a path may replace the running one with
// version wantVersion. A refusal is a *VerifyError.
type Verifier func(ctx context.Context, app, wantVersion, currentVersion string) error

// VerifyError is a check an app did not pass: "team", "signature",
// "gatekeeper" or "version".
type VerifyError struct {
	Check string
	Err   error
}

func (e *VerifyError) Error() string {
	return "the update failed the " + e.Check + " check: " + e.Err.Error()
}
func (e *VerifyError) Unwrap() error { return e.Err }
