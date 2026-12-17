package local

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Init (arch 002, C10): `orch init` in a folder the host admitted that is not
// an orch project yet. orch.init serves it on the server, and the desktop's
// Projects.InitOrch asks it of its own host for a local folder.

// initTimeout bounds one `orch init`.
const initTimeout = 2 * time.Minute

// initTail is how many lines of orch's output an error carries.
const initTail = 8

// initAdmit is what Init needs to admit the folder it was asked for.
type initAdmit struct {
	admit func(ctx context.Context, root string) (*os.Root, error)
}

// Init runs `orch init <root> --project-name <base>` by argv, with root as
// its working directory, and returns what orch printed. root must be a folder
// the host admitted (files.not_added otherwise, through Admit) and holds no
// tasks.json yet. The binary is Options.OrchBin (OrchBinFunc's answer when
// it has one): on the Mac the Mac's orch, in the daemon the daemon's own
// binary (the running executable when OrchBin is empty). The host's Env, when
// it has one, is the command's.
func (o *Orch) Init(ctx context.Context, root string) (string, error) {
	if o.init.admit == nil {
		return "", ErrNotAdded(root)
	}
	rt, err := o.init.admit(ctx, root)
	if err != nil {
		return "", err
	}
	_, statErr := rt.Stat("tasks.json")
	_ = rt.Close()
	if statErr == nil {
		return "", fmt.Errorf("%s is already an orch project", root)
	}

	bin := pickBin(o.binFunc, o.bin)
	switch {
	case bin == "":
		if bin, err = os.Executable(); err != nil {
			return "", fmt.Errorf("orch is not installed (or not on your PATH): %w", err)
		}
	case !strings.ContainsRune(bin, filepath.Separator):
		if bin, err = exec.LookPath(bin); err != nil {
			return "", fmt.Errorf("orch is not installed (or not on your PATH): %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "init", root, "--project-name", filepath.Base(root)) // #nosec G204 -- argv, the orch CLI on an admitted folder
	cmd.Dir = root
	cmd.Env = o.env
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("orch init failed: %w: %s", err, strings.TrimSpace(lastLines(string(out), initTail)))
	}
	return string(out), nil
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
