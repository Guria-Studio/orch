package appupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

// The self-check: before the exchange, the helper of the installed app runs
// the program of the verified copy, which shows that the new version loads on
// this Mac. It is the one failure that deleting the old app would make hurt.
//
// SelfCheckArg is a contract between versions, frozen like the manifest
// (docs/RELEASING.md): installed apps cannot be repaired remotely. A program
// given it prints its version, the release tag, on a line of its own, and
// exits 0, before it does anything else: no window, settings, state, network
// or lock, whatever its environment says.
const SelfCheckArg = "--self-check"

// ReasonSelfCheck is the new version not answering it.
const ReasonSelfCheck = "self-check"

// selfCheckTimeout bounds it. A first run reads the whole program and may be
// assessed by the system.
var selfCheckTimeout = 30 * time.Second

// AnswerSelfCheck prints version to out when args hold SelfCheckArg, wherever,
// and reports that the program must now end. main() asks it first.
func AnswerSelfCheck(args []string, version string, out io.Writer) bool {
	if !slices.Contains(args, SelfCheckArg) {
		return false
	}
	_, _ = fmt.Fprintln(out, version)
	return true
}

// selfCheck runs the program of app, which has passed Verify, and wants
// version back.
func selfCheck(ctx context.Context, run Runner, app, version string) error {
	name, err := run(ctx, plutilTool, "-extract", "CFBundleExecutable", "raw", "-o", "-",
		filepath.Join(app, "Contents", "Info.plist"))
	if err != nil {
		return fmt.Errorf("reading the program's name: %w", err)
	}
	program := strings.TrimSpace(string(name))
	if program == "" || program != path.Base(program) || program == "." || program == ".." {
		return fmt.Errorf("the program is named %q", program)
	}
	limited, cancel := context.WithTimeout(ctx, selfCheckTimeout)
	defer cancel()
	out, err := run(limited, filepath.Join(app, "Contents", "MacOS", program), SelfCheckArg)
	switch {
	case limited.Err() != nil:
		return errors.Join(errors.New("the new version did not answer"), limited.Err())
	case err != nil:
		return fmt.Errorf("the new version did not run: %w: %.500s", err, out)
	case !slices.Contains(strings.Split(strings.TrimSpace(string(out)), "\n"), version):
		return fmt.Errorf("the new version answered %.200q, not %s", out, version)
	}
	return nil
}
