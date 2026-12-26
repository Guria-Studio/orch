package local

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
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
	if err := o.initable(ctx, root); err != nil {
		return "", err
	}
	out, _, err := o.runOrch(ctx, root, "init", root, "--project-name", filepath.Base(root))
	if err != nil {
		return out, fmt.Errorf("orch init failed: %w: %s", err, strings.TrimSpace(lastLines(out, initTail)))
	}
	return out, nil
}

// InitWithRecipe is Init with a recipe and its choices as flags (F31.1.T4).
func (o *Orch) InitWithRecipe(ctx context.Context, root string, opts workspace.RecipeOptions) (string, error) {
	if err := o.initable(ctx, root); err != nil {
		return "", err
	}
	args := []string{"init", root, "--project-name", filepath.Base(root)}
	switch opts.Recipe {
	case "simple", "economic", "own":
		args = append(args, "--recipe", opts.Recipe)
	default:
		return "", errRecipeValue("recipe", opts.Recipe)
	}
	for _, f := range []struct{ flag, value string }{
		{"exec", opts.Exec}, {"review", opts.Review},
		{"ocr-provider", opts.OCRProvider}, {"work-branch", opts.WorkBranch},
	} {
		if f.value == "" {
			continue
		}
		if strings.HasPrefix(f.value, "-") {
			return "", errRecipeValue(f.flag, f.value)
		}
		args = append(args, "--"+f.flag, f.value)
	}
	out, _, err := o.runOrch(ctx, root, args...)
	if err != nil {
		if beforeRecipes(out) {
			return out, ErrRecipeUnsupported()
		}
		return out, fmt.Errorf("orch init failed: %w: %s", err, strings.TrimSpace(lastLines(out, initTail)))
	}
	return out, nil
}

// RecipeModels is `orch recipe models --json`: the models this host's CLIs
// list.
func (o *Orch) RecipeModels(ctx context.Context) (workspace.RecipeModels, error) {
	var got workspace.RecipeModels
	all, stdout, err := o.runOrch(ctx, "", "recipe", "models", "--json")
	switch {
	case err != nil && beforeRecipes(all):
		return got, ErrRecipeUnsupported()
	case err != nil:
		return got, fmt.Errorf("orch recipe models failed: %w: %s", err, strings.TrimSpace(lastLines(all, initTail)))
	}
	if err := json.Unmarshal([]byte(stdout), &got); err != nil {
		return got, fmt.Errorf("orch recipe models did not print JSON: %w", err)
	}
	return got, nil
}

// initable is nil for an admitted folder that is not an orch project yet.
func (o *Orch) initable(ctx context.Context, root string) error {
	if o.init.admit == nil {
		return ErrNotAdded(root)
	}
	rt, err := o.init.admit(ctx, root)
	if err != nil {
		return err
	}
	_, statErr := rt.Stat("tasks.json")
	_ = rt.Close()
	if statErr == nil {
		return fmt.Errorf("%s is already an orch project", root)
	}
	return nil
}

// runOrch runs the host's orch in dir and returns everything it printed, and
// its stdout alone.
func (o *Orch) runOrch(ctx context.Context, dir string, args ...string) (string, string, error) {
	bin := pickBin(o.binFunc, o.bin)
	var err error
	switch {
	case bin == "":
		if bin, err = os.Executable(); err != nil {
			return "", "", fmt.Errorf("orch is not installed (or not on your PATH): %w", err)
		}
	case !strings.ContainsRune(bin, filepath.Separator):
		if bin, err = exec.LookPath(bin); err != nil {
			return "", "", fmt.Errorf("orch is not installed (or not on your PATH): %w", err)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, initTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...) // #nosec G204 -- argv, the orch CLI on an admitted folder
	cmd.Dir = dir
	cmd.Env = o.env
	var all, stdout bytes.Buffer
	// One writer for both would let exec share a pipe and lose which is which.
	var mu sync.Mutex
	cmd.Stdout = writer(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		stdout.Write(p)
		return all.Write(p)
	})
	cmd.Stderr = writer(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return all.Write(p)
	})
	err = cmd.Run()
	return all.String(), stdout.String(), err
}

type writer func([]byte) (int, error)

func (w writer) Write(p []byte) (int, error) { return w(p) }

// beforeRecipes reports output of an orch that has no recipes.
func beforeRecipes(out string) bool {
	return strings.Contains(out, "unknown flag: --recipe") || strings.Contains(out, `unknown command "recipe"`)
}

// ErrRecipeUnsupported is init.recipe_unsupported.
func ErrRecipeUnsupported() error {
	return workspace.NewCoded("init.recipe_unsupported", "this orch is too old for recipes: upgrade it")
}

func errRecipeValue(field, value string) error {
	return workspace.NewCoded("init.recipe_value", "invalid "+field+": "+value, "field", field, "value", value)
}

func lastLines(s string, n int) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
