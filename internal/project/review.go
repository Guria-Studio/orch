package project

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// The operator's review of a task's work (#454): accept it, or send it back
// to its agent. Blocking is Move's. The CLI (`orch task accept`, `orch task
// note --retry`) and the dashboard's Changes tab go through these.

// EventPRMerged is the event an accepted task's merge is written as: the
// engine's own name for a PR merged outside the run.
const EventPRMerged = "pr_merged"

// EventMergedLocally is a task squash-merged into the base here, in place of
// a PR (vcs.provider: local, #455): by the run, or by the operator's Accept.
const EventMergedLocally = "merged_locally"

// CIFeedbackFile is where the failing CI logs and the verify's findings are
// left for the agent, inside its worktree; it is never committed. The name is
// Python's, and a contract with whatever the agent is told to read.
const CIFeedbackFile = worktree.FeedbackFile

// ErrNoPR is Accept's answer for a task with no PR to merge.
var ErrNoPR = errors.New("the task has no PR to merge")

// Accept merges the task's work. With a forge (vcs.provider github or
// gitlab) that is its PR, squashed, now: the operator has read the change.
// Which merge it is depends on the provider, and only here.
//
// It merges nothing it cannot account for: in local mode what the guard
// blocks, with a forge a branch holding commits the PR lacks, or a PR whose
// head it cannot read. The task is done only once the PR is merged.
func (s Steer) Accept(ctx context.Context, taskID string) (string, error) {
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", taskID, err)
	}
	if s.VCS.Provider == "local" {
		return s.acceptLocally(ctx, t)
	}
	if t.PRURL == "" {
		return "", fmt.Errorf("%s: %w", taskID, ErrNoPR)
	}
	if err := s.notDispatched(ctx, taskID); err != nil {
		return "", err
	}
	p := s.Provider
	if p == nil {
		p = vcs.NewProvider(s.VCS)
	}
	heads, ok := p.(vcs.HeadReader)
	if !ok {
		return "", fmt.Errorf("%s: this provider cannot read a PR's head; nothing was merged", taskID)
	}
	head, err := heads.PRHead(t.PRURL)
	if err != nil {
		return "", fmt.Errorf("%s is not accepted, and nothing was merged: reading %s from the forge failed, so what it holds is unknown. "+
			"Check the connection and `%s auth status`, then accept again: %w", taskID, t.PRURL, forgeCLI(s.VCS.Provider), err)
	}
	if head.State != vcs.PRClosed { // a closed PR's refusal is the forge's
		if err := s.leftBehind(ctx, t, head); err != nil {
			return "", err
		}
	}
	if head.State != vcs.PRMerged {
		mergeErr := p.MergePR(t.PRURL, true, false)
		// Read back either way: a merge queue or auto-merge takes it without
		// merging, and somebody else may have merged it a moment ago.
		after, err := heads.PRHead(t.PRURL)
		switch {
		case err == nil && after.State == vcs.PRMerged:
		case mergeErr != nil:
			return "", fmt.Errorf("merging %s: %w", t.PRURL, mergeErr)
		case err != nil:
			return "", fmt.Errorf("the merge of %s was asked for, but whether it happened could not be read, so %s was not marked done; accept again: %w",
				t.PRURL, taskID, err)
		default:
			return fmt.Sprintf("%s: %s is queued to merge and not merged yet, so the task stays %s. Accept it again once it has merged",
				taskID, t.PRURL, t.Status), nil
		}
	}
	first, err := MarkMerged(ctx, s.Backend, taskID, t.PRURL, OperatorAuthor)
	if err != nil {
		return "", fmt.Errorf("the PR is merged, but recording it failed: %w", err)
	}
	// success, as the run's poller writes for a PR merged outside it: the
	// column has no "merged", and it stops the poller watching the row.
	if err := s.Backend.SetTaskCIStatus(ctx, taskID, "success"); err != nil {
		return "", fmt.Errorf("the PR is merged, but recording it failed: %w", err)
	}
	if !first {
		return fmt.Sprintf("%s accepted: %s was already merged and recorded", taskID, t.PRURL), nil
	}
	if err := s.Backend.AppendEvent(ctx, "", state.Event{
		EventType: EventPRMerged,
		TaskID:    taskID,
		TS:        state.FormatTS(time.Now()),
		Extra:     map[string]any{"pr_url": t.PRURL, "accepted_by": s.Source, "pid": os.Getpid()},
	}); err != nil {
		return "", fmt.Errorf("the PR is merged, but recording it failed: %w", err)
	}
	return fmt.Sprintf("%s accepted: %s merged", taskID, t.PRURL), nil
}

func forgeCLI(provider string) string {
	if provider == "gitlab" {
		return "glab"
	}
	return "gh"
}

// notDispatched refuses while the task's agent is at work: what it has not
// committed or pushed yet would be left out of the merge.
func (s Steer) notDispatched(ctx context.Context, taskID string) error {
	rows, err := s.Backend.InFlightDispatches(ctx)
	if err != nil {
		return fmt.Errorf("reading the running dispatches: %w", err)
	}
	for _, d := range rows {
		if d.TaskID == taskID && DispatchAlive(d) {
			return fmt.Errorf("%s is running: %w; stop it first", taskID, ErrRunOwnsTask)
		}
	}
	return nil
}

// leftBehind is the error when orch/<id> here holds commits the PR does not,
// which the Changes tab shows and a merge would leave out, or when that
// cannot be told.
func (s Steer) leftBehind(ctx context.Context, t state.TaskRuntime, head vcs.PRHead) error {
	if s.Root == "" {
		return nil
	}
	base := s.baseBranch()
	m := worktree.NewManager(s.Root, false)
	branch := m.BranchName(t.ID)
	n, err := m.Unpushed(t.ID, head.SHA, base)
	if err != nil {
		return fmt.Errorf("%s is not accepted, and nothing was merged: %s could not be compared with the head of %s. "+
			"Run `git fetch origin %s` and accept again: %w", t.ID, branch, t.PRURL, branch, err)
	}
	if n == 0 {
		return nil
	}
	left := fmt.Sprintf("%s has %d commit(s) that the PR's head (%.7s) does not have", branch, n, head.SHA)
	read := fmt.Sprintf("`git log %.7s..%s`", head.SHA, branch)
	if head.State == vcs.PRMerged {
		return fmt.Errorf("%s is not marked done: %s is already merged, but %s. Read them with %s; publish them with "+
			"`git push -u origin %s` and `%s`, or delete the branch to drop them, then accept again",
			t.ID, t.PRURL, left, read, branch, newPR(s.VCS.Provider, branch, base))
	}
	// Pushing publishes every commit, so they pass the guard first.
	blocked, _, err := GuardBranch(ctx, s.Root, head.SHA, "refs/heads/"+branch, s.Guard)
	if err != nil {
		return fmt.Errorf("%s is not accepted, and nothing was merged: %s, and checking them failed: %w", t.ID, left, err)
	}
	if len(blocked) > 0 {
		return fmt.Errorf("%s is not accepted, and nothing was merged: %s, and the pre-PR guard (guard.* in config.yaml) found in them\n%s\n"+
			"Take that out of the branch's history, not only its last commit, before pushing it, then accept again",
			t.ID, left, indented(blocked))
	}
	return fmt.Errorf("%s is not accepted, and nothing was merged: %s, so merging would leave them out. "+
		"Read them with %s, push them with `git push origin %s`, let CI run and accept again", t.ID, left, read, branch)
}

// newPR is the command that opens a PR from branch.
func newPR(provider, branch, base string) string {
	if provider == "gitlab" {
		return fmt.Sprintf("glab mr create --source-branch %s --target-branch %s", branch, base)
	}
	return fmt.Sprintf("gh pr create --head %s --base %s", branch, base)
}

func (s Steer) baseBranch() string {
	if s.BaseBranch == "" {
		return "main"
	}
	return s.BaseBranch
}

func indented(lines []string) string { return "    " + strings.Join(lines, "\n    ") }

// acceptLocally lands the task as the run does in local mode (#455): its
// pending work committed, then orch/<id> squash-merged into the base with
// worktree.LandLocally. A conflict changes nothing: it is the operator's
// error, naming the files, and Send back hands them to the agent.
func (s Steer) acceptLocally(ctx context.Context, t state.TaskRuntime) (string, error) {
	if t.Status == model.StatusInProgress {
		return "", fmt.Errorf("%s is running: %w; stop it first", t.ID, ErrRunOwnsTask)
	}
	task := model.Task{ID: t.ID}
	if s.TasksJSON != "" {
		tf, err := model.LoadTasksFile(s.TasksJSON)
		if err != nil {
			return "", err
		}
		if i := slices.IndexFunc(tf.Tasks, func(d model.Task) bool { return d.ID == t.ID }); i >= 0 {
			task = tf.Tasks[i]
		}
	}
	base := s.baseBranch()
	m := worktree.NewManager(s.Root, false)
	// The guard reads what is about to be merged, pending work included,
	// before anything is committed or removed.
	preview, err := m.Preview(t.ID)
	if err != nil {
		return "", fmt.Errorf("reading %s's work: %w", t.ID, err)
	}
	blocked, warned, err := GuardBranch(ctx, s.Root, "refs/heads/"+base, preview, s.Guard)
	if err != nil {
		return "", err
	}
	if len(blocked) > 0 {
		where := ""
		if m.Exists(t.ID) {
			where = " (in " + m.WorktreePath(t.ID) + ")"
		}
		return "", fmt.Errorf("%s is not accepted, and nothing was changed: the pre-PR guard (guard.* in config.yaml) found\n%s\n"+
			"Take it out of the history of %s%s, not only its last commit, and accept it again",
			t.ID, indented(blocked), m.BranchName(t.ID), where)
	}
	warning := ""
	if len(warned) > 0 {
		warning = "\nwarning: the pre-PR guard found, in " + m.BranchName(t.ID) + ":\n" + indented(warned)
	}
	if m.Exists(t.ID) {
		if err := os.Remove(filepath.Join(m.WorktreePath(t.ID), CIFeedbackFile)); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("removing the feedback file: %w", err)
		}
		if _, err := m.CommitPending(t.ID, t.ID+": orch auto-commit"); err != nil {
			return "", fmt.Errorf("committing %s's pending work: %w", t.ID, err)
		}
	}
	title, body := PRText(task)
	res, err := m.LandLocally(t.ID, base, title+"\n\n"+body)
	if err != nil {
		return "", fmt.Errorf("merging %s into %s: %w", m.BranchName(t.ID), base, err)
	}
	if len(res.Conflicts) > 0 {
		return "", fmt.Errorf("%s conflicts with %s in %s; nothing was merged: send it back for its agent to resolve",
			m.BranchName(t.ID), base, strings.Join(res.Conflicts, ", "))
	}
	if t.Status != model.StatusDone {
		if err := s.Backend.Transition(ctx, t.ID, model.StatusDone, state.Note{Author: OperatorAuthor, Body: "accepted"}); err != nil {
			return "", fmt.Errorf("the work is on %s, but marking %s done failed: %w", base, t.ID, err)
		}
	}
	if err := s.Backend.AppendEvent(ctx, "", state.Event{
		EventType: EventMergedLocally,
		TaskID:    t.ID,
		TS:        state.FormatTS(time.Now()),
		Extra:     map[string]any{"base": base, "commit": res.Commit, "accepted_by": s.Source, "pid": os.Getpid()},
	}); err != nil {
		return "", fmt.Errorf("the work is on %s, but recording it failed: %w", base, err)
	}
	if res.Commit == "" {
		return fmt.Sprintf("%s accepted: nothing to merge, %s already has its work%s", t.ID, base, warning), nil
	}
	return fmt.Sprintf("%s accepted: merged into %s as %.7s%s", t.ID, base, res.Commit, warning), nil
}

// PRText is a task's PR title and body, and its local squash commit's
// message: the run's and Accept's one spelling.
func PRText(task model.Task) (title, body string) {
	spec := task.SpecRef
	if spec == "" {
		spec = "n/a"
	}
	title = task.Title
	if title == "" {
		title = task.ID
	}
	return title, strings.TrimSpace(fmt.Sprintf("Task: `%s`\nSpec: %s\n\n%s", task.ID, spec, task.Reason))
}

// SendBack returns a finished or blocked task to its agent: the note reaches
// its next attempt's prompt, and the task goes back to todo for `orch run` to
// dispatch again.
func (s Steer) SendBack(ctx context.Context, taskID, note string) (StopResult, error) {
	if err := s.Note(ctx, taskID, note); err != nil {
		return StopResult{}, err
	}
	return s.Move(ctx, taskID, model.StatusTodo, "sent back by the operator")
}
