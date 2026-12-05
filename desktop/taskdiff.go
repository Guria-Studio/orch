package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// Task diff (C5 of docs/arch/001-ide-navigation-and-task-review.md): what a
// task's agent has right now, against the merge-base with the project's base
// branch. This file is the skeleton F4 fixes: the types, the three bound
// methods and the source resolution. The list is filled in taskdiff_list.go
// and a file's two sides in taskdiff_file.go.

// maxConfigBytes caps each config file read to find the base branch. A
// config past it is refused (git.config_too_large), not truncated: half a
// YAML file says nothing.
const maxConfigBytes = 1 << 20

// configReadTimeout is the deadline of loading the project's config: opening,
// reading and parsing both files.
const configReadTimeout = 5 * time.Second

// configReadContext is the context a config load runs under; a test swaps it
// for one it cancels itself.
var configReadContext = func() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), configReadTimeout)
}

// loadBaseBranch is the config load projectBaseBranch runs under its
// deadline; a test swaps it for one that blocks.
var loadBaseBranch = readBaseBranch

// configLoads holds a slot for each config load running. A load its deadline
// gave up on keeps its slot until its read returns: a stuck filesystem holds
// at most cap(configLoads) goroutines, and the calls after them time out
// without starting another read.
var configLoads = make(chan struct{}, 8)

// TaskSource says where a task's changes are read from. Errors are
// value-style, like GitStatus: Error is the English sentence, ErrorCode the
// code the page translates and Params the values the sentence embeds.
type TaskSource struct {
	Kind         string            `json:"kind"` // "worktree" | "branch" | "remote" | "none"
	Root         string            `json:"root"` // worktree root when Kind == "worktree"
	Ref          string            `json:"ref"`  // orch/<id> | origin/orch/<id>
	WorktreeGone bool              `json:"worktreeGone"`
	Error        string            `json:"error,omitempty"`
	ErrorCode    string            `json:"errorCode,omitempty"`
	Params       map[string]string `json:"params,omitempty"`
}

// TaskDiffEntry is one changed file.
type TaskDiffEntry struct {
	Status  string `json:"status"` // "A" | "M" | "D" | "R"
	Path    string `json:"path"`
	OldPath string `json:"oldPath,omitempty"`
}

// TaskDiffList is a task's changed files.
type TaskDiffList struct {
	Source    TaskSource        `json:"source"`
	BaseRef   string            `json:"baseRef"`   // origin/main | main
	MergeBase string            `json:"mergeBase"` // full sha
	Head      string            `json:"head"`      // tip sha (branch) or "" (live)
	Files     []TaskDiffEntry   `json:"files"`
	Truncated bool              `json:"truncated"` // more than maxTaskDiffFiles
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}

// DiffSide is one side of a file's diff.
type DiffSide struct {
	Text     string `json:"text"`
	Missing  bool   `json:"missing"` // added (left) / deleted (right)
	Binary   bool   `json:"binary"`
	TooLarge bool   `json:"tooLarge"`
}

// TaskDiffSides is a file's two sides: the merge-base's and the task's.
type TaskDiffSides struct{ Base, Head DiffSide }

// baseRefPattern is what a base branch name may be. validBaseRef adds the
// rules a character class cannot say. "/" is allowed: this repo's own base is
// desktop/wails-ide.
var baseRefPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/-]*$`)

func validBaseRef(ref string) bool {
	return baseRefPattern.MatchString(ref) &&
		!strings.Contains(ref, "..") && !strings.Contains(ref, "//") && !strings.Contains(ref, "@{") &&
		!strings.HasSuffix(ref, "/") && !strings.HasSuffix(ref, ".lock") && !strings.Contains(ref, "/.") &&
		!strings.Contains(ref, ".lock/")
}

// fullSha is a full object name: 40 hex (sha-1) or 64 (sha-256), either case.
var fullSha = regexp.MustCompile(`^(?:[0-9a-fA-F]{40}|[0-9a-fA-F]{64})$`)

// noSource is a TaskSource that says why there is none.
func noSource(code, text string, kv ...string) TaskSource {
	c := newCoded(code, text, kv...)
	return TaskSource{Kind: "none", Error: c.Error(), ErrorCode: c.Code, Params: c.Params}
}

// noSourceErr is noSource for an error that is already coded.
func noSourceErr(err error) TaskSource {
	var c *Coded
	if errors.As(err, &c) {
		return TaskSource{Kind: "none", Error: err.Error(), ErrorCode: c.Code, Params: c.Params}
	}
	return TaskSource{Kind: "none", Error: err.Error()}
}

// asError is a source's reason as an error, coded when the source has a code.
func (s TaskSource) asError() error {
	kv := make([]string, 0, 2*len(s.Params))
	for k, v := range s.Params {
		kv = append(kv, k, v)
	}
	if s.ErrorCode == "" {
		return errors.New(s.Error)
	}
	return codedErr(s.ErrorCode, s.Error, kv...)
}

// TaskSource is bound: where projectRoot's task taskID has its changes, the
// live worktree first. A reason there is none is in the value, not a Go error.
func (g *Git) TaskSource(projectRoot, taskID string) TaskSource {
	src, _ := g.resolveTask(projectRoot, taskID)
	return src
}

// TaskDiff is bound: the files taskID changed against the merge-base with the
// project's base branch.
func (g *Git) TaskDiff(projectRoot, taskID string) TaskDiffList {
	src, base := g.resolveTask(projectRoot, taskID)
	if src.Error != "" {
		return TaskDiffList{Source: src, Files: []TaskDiffEntry{}, Error: src.Error, ErrorCode: src.ErrorCode, Params: src.Params}
	}
	return g.taskDiffList(projectRoot, src, base)
}

// TaskDiffFile is bound: the two sides of one file of TaskDiff's list. It
// resolves the source itself, never trusting a root from the page, and takes
// mergeBase and head (empty for a live source) only as full hex shas.
func (g *Git) TaskDiffFile(projectRoot, taskID string, e TaskDiffEntry, mergeBase, head string) (TaskDiffSides, error) {
	src, _ := g.resolveTask(projectRoot, taskID)
	if src.Error != "" {
		return TaskDiffSides{}, src.asError()
	}
	if err := checkDiffShas(src, mergeBase, head); err != nil {
		return TaskDiffSides{}, err
	}
	return g.taskDiffSides(projectRoot, src, e, mergeBase, head)
}

// checkDiffShas is nil when mergeBase is a full sha and head is one too, or
// is empty for a live source: only a worktree has no tip commit, so a branch
// or remote source with no head is refused.
func checkDiffShas(src TaskSource, mergeBase, head string) error {
	if !fullSha.MatchString(mergeBase) {
		return codedErr("git.bad_ref", mergeBase+" is not a valid branch name or commit", "ref", mergeBase)
	}
	if head == "" && src.Kind == "worktree" {
		return nil
	}
	if !fullSha.MatchString(head) {
		return codedErr("git.bad_ref", head+" is not a valid branch name or commit", "ref", head)
	}
	return nil
}

// resolveTask is what the three methods share: projectRoot must be an orch
// project the person added, taskID a task id and the project's base branch a
// valid ref; then the live worktree is the source, else branchSource says. On
// a refusal src has Kind "none" and the reason; base is the base branch name
// (not yet a ref: F4.2 picks origin/<base> or <base>).
func (g *Git) resolveTask(projectRoot, taskID string) (src TaskSource, base string) {
	root, err := g.files().openAdded(projectRoot)
	if err != nil {
		return noSourceErr(errNotAdded(projectRoot)), ""
	}
	// The config is read through root, so a symlink inside the project cannot
	// lead the read out. A read the deadline gave up on may still hold it:
	// os.Root closes its descriptor once its last operation returns.
	defer func() { _ = root.Close() }()
	if projects, _ := g.projects.portfolioRoots(); !slices.Contains(projects, projectRoot) {
		return noSourceErr(errNotAdded(projectRoot)), ""
	}
	if !validTaskID(taskID) {
		return noSource("git.bad_task_id", taskID+" is not a task id", "task", taskID), ""
	}
	base, err = projectBaseBranch(root)
	if err != nil {
		return noSourceErr(err), ""
	}
	if !validBaseRef(base) {
		return noSource("git.bad_ref", base+" is not a valid branch name or commit", "ref", base), base
	}
	if wtRoot, err := g.projects.liveWorktree(projectRoot, taskID); err == nil {
		// The branch as orch names it (orch/<id>), not spelled here.
		return TaskSource{Kind: "worktree", Root: wtRoot, Ref: worktree.NewManager(projectRoot, false).BranchName(taskID)}, base
	}
	return g.branchSource(projectRoot, taskID), base
}

// projectBaseBranch is dispatch.base_branch of the project's config, "main"
// when it has none, read by loadBaseBranch under configReadContext's
// deadline. Every failure is coded (git.config_*): the loader's own words
// name temp paths and parser internals and stay here.
func projectBaseBranch(root *os.Root) (string, error) {
	ctx, cancel := configReadContext()
	defer cancel()
	select {
	case configLoads <- struct{}{}:
	case <-ctx.Done():
		return "", errConfigTimeout()
	}
	type result struct {
		base string
		err  error
	}
	done := make(chan result, 1)
	// The load runs apart: Go cannot interrupt an open, stat or read stuck on
	// the filesystem, so the method stops waiting at the deadline and the
	// load finishes, or not, on its own, holding its slot until it does.
	go func() {
		defer func() { <-configLoads }()
		base, err := loadBaseBranch(root)
		done <- result{base, err}
	}()
	select {
	case r := <-done:
		return r.base, r.err
	case <-ctx.Done():
		return "", errConfigTimeout()
	}
}

func errConfigTimeout() error {
	return codedErr("git.config_timeout", "reading the project's config took too long")
}

func errConfigUnreadable(file string) error {
	return codedErr("git.config_unreadable", "the project's config "+file+" could not be read", "file", file)
}

// readBaseBranch loads the project's config as configuredAgents does
// (config.ResolvePaths for where it lives, config.Load for what it says),
// but reads both files config.Load reads, the config and the older
// dashboard.yaml that wins over it, through root, capped at maxConfigBytes,
// and loads them from a private copy: config.Load opens files by name, and a
// name inside the project may be a symlink out of it.
func readBaseBranch(root *os.Root) (string, error) {
	cfgRel := filepath.Join(".orchestrator", "config.yaml")
	// ResolvePaths reads no file's content: it stats and lists the state
	// layout to pick paths.Layout (unused here), under this load's deadline.
	paths, err := config.ResolvePaths(root.Name(), "", "")
	if err != nil {
		return "", errConfigUnreadable(cfgRel)
	}
	// ResolvePaths may place the config elsewhere (a root inside a task
	// worktree resolves to its project): only one inside root is read.
	if paths.Root != filepath.Clean(root.Name()) {
		return "", errConfigUnreadable(cfgRel)
	}
	if cfgRel, err = filepath.Rel(paths.Root, paths.ConfigYAML); err != nil || !filepath.IsLocal(cfgRel) {
		return "", errConfigUnreadable(filepath.Base(paths.ConfigYAML))
	}
	const dashboardYAML = "dashboard.yaml" // config.Load's override, beside the project root
	bodies := map[string][]byte{}
	for _, name := range []string{cfgRel, dashboardYAML} {
		body, ok, err := readConfigFile(root, name)
		if err != nil {
			return "", err
		}
		if ok {
			bodies[name] = body
		}
	}
	if len(bodies) == 0 {
		return "main", nil
	}
	dir, err := os.MkdirTemp("", "orch-base-")
	if err != nil {
		return "", errConfigUnreadable(cfgRel)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	for name, body := range bodies {
		dst := filepath.Join(dir, name)
		if os.MkdirAll(filepath.Dir(dst), 0o700) != nil || os.WriteFile(dst, body, 0o600) != nil {
			return "", errConfigUnreadable(name)
		}
	}
	res, err := config.Load(filepath.Join(dir, cfgRel), dir)
	if err != nil {
		return "", codedErr("git.config_invalid", "the project's config is not valid")
	}
	return res.Config.Dispatch.BaseBranch, nil
}

// readConfigFile is name's bytes through root. A file that is not there is
// not an error; one that leaves root, is not a regular file or cannot be read
// is git.config_unreadable, and one past maxConfigBytes git.config_too_large.
func readConfigFile(root *os.Root, name string) (body []byte, found bool, err error) {
	// O_NONBLOCK: opening a FIFO for reading would wait for a writer for
	// ever, holding a load slot; this way it opens at once and the
	// regular-file check refuses it.
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, errConfigUnreadable(name)
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, false, errConfigUnreadable(name)
	}
	tooLarge := codedErr("git.config_too_large", "the project's config "+name+" is over "+strconv.Itoa(maxConfigBytes)+" bytes",
		"file", name, "limit", strconv.Itoa(maxConfigBytes))
	if fi.Size() > maxConfigBytes {
		return nil, false, tooLarge
	}
	b, err := io.ReadAll(io.LimitReader(f, maxConfigBytes+1))
	if err != nil {
		return nil, false, errConfigUnreadable(name)
	}
	if len(b) > maxConfigBytes { // it grew since the stat
		return nil, false, tooLarge
	}
	return b, true, nil
}
