package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/hooks"
	"github.com/Guria-Studio/orch/internal/ocrtool"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Personal is the person's consent in Settings (F30): approve Open Code Review
// for a project of this Mac, and see and approve the hooks of
// ~/.orch/hooks.yaml. Bound to the window only: no HTTP route and no MCP tool
// reaches it. Every rule is internal/approvals' and internal/hooks', the ones
// `orch approve` and a run use.
type Personal struct{ projects *Projects }

// PersonalState is what the section shows for one folder.
type PersonalState struct {
	// Server: the folder is on a server, where Commands approve; nothing is
	// approved here.
	Server   bool     `json:"server"`
	Commands []string `json:"commands"`
	// OCR is nil when the project's reviewer is not ocr.
	OCR       *PersonalOCR   `json:"ocr"`
	Hooks     []PersonalHook `json:"hooks"`
	HooksPath string         `json:"hooksPath"`
	// Ignored is why the whole hooks file is left out.
	Ignored  string   `json:"ignored"`
	Warnings []string `json:"warnings"`
}

// PersonalOCR is what an approval of Open Code Review holds for. The window
// gives it back as it showed it.
type PersonalOCR struct {
	Folder   string `json:"folder"`
	Origin   string `json:"origin"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Approved bool   `json:"approved"`
	// Problem is why there is nothing to approve.
	Problem string `json:"problem"`
}

// PersonalHook is one hook as it is now, its text safe to show.
type PersonalHook struct {
	Hash     string   `json:"hash"`
	Events   []string `json:"events"`
	Command  []string `json:"command"`
	Covers   []string `json:"covers"`
	TimeoutS int      `json:"timeoutS"`
	Approved bool     `json:"approved"`
	Problem  string   `json:"problem"`
	Result   string   `json:"result"`
	At       string   `json:"at"`
}

// PersonalAnswer is an approval's. Changed: what was shown is not what is
// there now, so nothing was written.
type PersonalAnswer struct {
	State   PersonalState `json:"state"`
	Changed bool          `json:"changed"`
}

const ignoredPrefix = "the hooks file is ignored: "

// Read is bound: the state of root. It writes nothing.
func (s *Personal) Read(ctx context.Context, root string) (PersonalState, error) {
	st := PersonalState{Commands: []string{}, Hooks: []PersonalHook{}, Warnings: []string{}}
	if strings.HasPrefix(root, remotePrefix) {
		_, path, _, err := workspace.ParseRoot(root)
		if err != nil {
			return st, err
		}
		st.Server = true
		// A command with a character that does not show would not be what it
		// looks like.
		if approvals.Printable(path) == path {
			arg := "'" + strings.ReplaceAll(path, "'", `'\''`) + "'"
			st.Commands = []string{"orch approve ocr --project-root " + arg, "orch approve hooks --project-root " + arg}
		}
		return st, nil
	}
	if err := s.added(root); err != nil {
		return st, err
	}
	approved, err := approvals.Path()
	if err != nil {
		return st, err
	}
	warn := func(msg string) { st.Warnings = append(st.Warnings, msg) }
	reader := approvals.NewReader(approved, root, warn)
	st.OCR = readOCR(ctx, reader, root)

	hooksPath, err := hooks.Path()
	if err != nil {
		return st, err
	}
	st.HooksPath = approvals.Printable(hooksPath)
	list, warnings := hooks.Load(hooksPath)
	for _, w := range warnings {
		if reason, ok := strings.CutPrefix(w, ignoredPrefix); ok {
			st.Ignored = reason
		} else {
			warn(w)
		}
	}
	var results map[string]hooks.Result
	if statusPath, err := hooks.StatusPath(); err == nil {
		if results, err = hooks.LoadStatus(statusPath); err != nil {
			warn(err.Error())
		}
	}
	for _, h := range list {
		shown := PersonalHook{Events: h.Events, Command: quotedArgs(h.Command), Covers: quotedArgs(slices.Compact(approvals.HookFiles(h.Command))), TimeoutS: h.TimeoutS}
		if shown.Hash, err = h.Hash(); err != nil {
			shown.Problem = approvals.Printable(err.Error())
		} else {
			shown.Approved = reader.Hook(shown.Hash)
			last := results[shown.Hash]
			shown.Result, shown.At = approvals.Printable(last.Result), approvals.Printable(last.At)
		}
		st.Hooks = append(st.Hooks, shown)
	}
	return st, nil
}

func readOCR(ctx context.Context, reader *approvals.Reader, root string) *PersonalOCR {
	problem := func(err error) *PersonalOCR {
		return &PersonalOCR{Problem: approvals.Printable(err.Error())}
	}
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return problem(err)
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return problem(fmt.Errorf("config: %w", err))
	}
	v := res.Config.Verify
	if v.Reviewer != "ocr" {
		return nil
	}
	if v.ReviewModel == "" {
		return problem(errors.New("this project names no model: set verify.review_model"))
	}
	if err := approvals.ValidOCR(v.OCRProvider, v.ReviewModel); err != nil {
		return problem(err)
	}
	key, err := approvals.ProjectKey(paths.Root)
	if err != nil {
		return problem(err)
	}
	origin, err := approvals.Origin(ctx, key)
	if err != nil {
		return problem(err)
	}
	return &PersonalOCR{
		Folder: approvals.Printable(key), Origin: approvals.Printable(origin),
		Provider: v.OCRProvider, Model: v.ReviewModel,
		Approved: reader.OCR(ctx, v.OCRProvider, v.ReviewModel),
	}
}

// ApproveOCR is bound: approves Open Code Review for root only if it is still
// exactly what the window showed.
func (s *Personal) ApproveOCR(ctx context.Context, root string, shown PersonalOCR) (PersonalAnswer, error) {
	st, err := s.asPerson(ctx, root)
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	now := st.OCR
	if now == nil || now.Problem != "" || shown.Folder != now.Folder || shown.Origin != now.Origin ||
		shown.Provider != now.Provider || shown.Model != now.Model {
		return PersonalAnswer{State: st, Changed: true}, nil
	}
	path, err := approvals.Path()
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	key, err := approvals.ProjectKey(root)
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	origin, err := approvals.Origin(ctx, key)
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	if approvals.Printable(origin) != shown.Origin {
		return PersonalAnswer{State: st, Changed: true}, nil
	}
	entry := approvals.OCR{Origin: origin, Provider: shown.Provider, Model: shown.Model}
	if err := approvals.ApproveOCR(path, key, entry, time.Now()); err != nil {
		return PersonalAnswer{State: st}, err
	}
	st, err = s.Read(ctx, root)
	return PersonalAnswer{State: st}, err
}

// ApproveHook is bound: approves the one hook with this hash, if a hook still
// has it.
func (s *Personal) ApproveHook(ctx context.Context, root, hash string) (PersonalAnswer, error) {
	st, err := s.asPerson(ctx, root)
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	if hash == "" || !slices.ContainsFunc(st.Hooks, func(h PersonalHook) bool { return h.Hash == hash }) {
		return PersonalAnswer{State: st, Changed: true}, nil
	}
	path, err := approvals.Path()
	if err != nil {
		return PersonalAnswer{State: st}, err
	}
	if err := approvals.ApproveHooks(path, root, []string{hash}, time.Now()); err != nil {
		return PersonalAnswer{State: st}, err
	}
	st, err = s.Read(ctx, root)
	return PersonalAnswer{State: st}, err
}

// asPerson reads the state again before an approval, which only a person of
// this Mac gives.
func (s *Personal) asPerson(ctx context.Context, root string) (PersonalState, error) {
	none := PersonalState{Commands: []string{}, Hooks: []PersonalHook{}, Warnings: []string{}}
	if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
		return none, errors.New("approving is for a person: ORCH_TASK_ID is set, so this is a task's agent")
	}
	if strings.HasPrefix(root, remotePrefix) {
		return none, errors.New("this folder is on a server: approve it there")
	}
	return s.Read(ctx, root)
}

// added refuses a folder that is not one of this Mac's.
func (s *Personal) added(root string) error {
	if !slices.Contains(s.projects.folders(), root) {
		return fmt.Errorf("%s is not a folder of this window", approvals.Printable(root))
	}
	return nil
}

// quotedArgs shows each element apart and whole, as `orch approve` does, with
// no character left that does not show.
func quotedArgs(argv []string) []string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if p := approvals.Printable(a); p != a {
			out[i] = p
		} else {
			out[i] = strconv.Quote(a)
		}
	}
	return out
}

// PersonalOCRTool is what this Mac has of Open Code Review.
type PersonalOCRTool struct {
	Installed bool   `json:"installed"`
	Version   string `json:"version"`
	Minimum   string `json:"minimum"`
	TooOld    bool   `json:"tooOld"`
	// Other is the path of an `ocr` that is another program.
	Other string `json:"other"`
	// Problem is why an installed ocr could not be checked.
	Problem string `json:"problem"`
	// KeyCommand and TestCommand reach orch's own OCR settings.
	KeyCommand  string `json:"keyCommand"`
	TestCommand string `json:"testCommand"`
	// Brew: Homebrew is here to install it with.
	Brew bool `json:"brew"`
}

// OCRTool is bound: whether ocr is installed and new enough, and whether
// there is a Homebrew. It runs `ocr version` and nothing else: installing,
// the key and the connection test are commands the person runs in a terminal.
func (s *Personal) OCRTool(ctx context.Context) PersonalOCRTool {
	home, _ := userHomeDir()
	env := os.Environ()
	if path, _ := findCLI(home, "ocr"); path != "" {
		env = append(env, "PATH="+filepath.Dir(path)+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	c := ocrtool.CheckOCR(ctx, env)
	brew, _ := findCLI(home, "brew")
	key, test, err := ocrCommands()
	if err != nil && c.Problem == "" {
		c.Problem = err.Error()
	}
	return PersonalOCRTool{
		KeyCommand: key, TestCommand: test,
		Installed: c.Installed, Version: c.Version, Minimum: ocrtool.MinOCRVersion, TooOld: c.TooOld,
		Problem: approvals.Printable(c.Problem), Other: approvals.Printable(c.Other), Brew: brew != "",
	}
}

// ocrCommands are the commands the person runs to set the key and to test it,
// both against orch's own OCR settings, the ones its reviews read.
func ocrCommands() (key, test string, err error) {
	dir, err := ocrtool.Home()
	if err != nil {
		return "", "", err
	}
	// One that does not show would not be what the person reads.
	if approvals.Printable(dir) != dir {
		return "", "", fmt.Errorf("the path of %s has characters that do not show", approvals.Printable(dir))
	}
	arg := "'" + strings.ReplaceAll(dir, "'", `'\''`) + "'"
	return "mkdir -p -m 700 " + arg + " && OCR_HOME=" + arg + " ocr config provider", "OCR_HOME=" + arg + " ocr llm test", nil
}
