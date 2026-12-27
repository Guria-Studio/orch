package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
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
// It merges nothing it cannot account for: never under a live agent, in local
// mode nothing the guard blocks, with a forge not while the branch here holds
// commits the PR lacks, and only the head it has checked. The task is done
// only once the PR is merged.
func (s Steer) Accept(ctx context.Context, taskID string) (msg string, err error) {
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", taskID, err)
	}
	// A task that waits for a person over a test is checked again, not merged.
	if msg, handled, err := s.acceptTests(ctx, t); handled {
		return msg, err
	}
	defer func() {
		if err == nil && s.Root != "" {
			worktree.NewManager(s.Root, false).ForgetHanded(taskID)
		}
	}()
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
	heads, reads := p.(vcs.HeadReader)
	merger, merges := p.(vcs.HeadMerger)
	if !reads || !merges {
		return "", fmt.Errorf("%s: this provider cannot read a PR's head; nothing was merged", taskID)
	}
	head, err := heads.PRHead(t.PRURL)
	if err != nil {
		return "", fmt.Errorf("%s is not accepted, and nothing was merged: reading %s from the forge failed, so what it holds is unknown. "+
			"Check the connection and `%s auth status`, then accept again: %w", taskID, t.PRURL, forgeCLI(s.VCS.Provider), err)
	}
	if head.State != vcs.PRMerged {
		if err := commentsWaiting(t); err != nil {
			return "", err
		}
	}
	if head.State != vcs.PRClosed { // a closed PR's refusal is the forge's
		if err := s.leftBehind(ctx, t, head); err != nil {
			return "", err
		}
	}
	warning := s.uncommittedWarning(taskID)
	if head.State != vcs.PRMerged {
		mergeErr := merger.MergeHead(t.PRURL, head.SHA)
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
			record := state.Note{Author: OperatorAuthor, Kind: state.NoteKindDecision, Body: t.PRURL, Decision: "merge_queued", Via: s.via()}
			if err := s.addNote(ctx, taskID, record); err != nil {
				warning += fmt.Sprintf(" (and the task does not say so: %v)", err)
			}
			return fmt.Sprintf("%s: %s is queued to merge and not merged yet, so the task stays %s. Accept it again once it has merged%s",
				taskID, t.PRURL, t.Status, warning), nil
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
		return fmt.Sprintf("%s accepted: %s was already merged and recorded%s", taskID, t.PRURL, warning), nil
	}
	if err := s.Backend.AppendEvent(ctx, "", state.Event{
		EventType: EventPRMerged,
		TaskID:    taskID,
		TS:        state.FormatTS(time.Now()),
		Extra:     map[string]any{"pr_url": t.PRURL, "accepted_by": s.Source, "pid": os.Getpid()},
	}); err != nil {
		return "", fmt.Errorf("the PR is merged, but recording it failed: %w", err)
	}
	return fmt.Sprintf("%s accepted: %s merged%s", taskID, t.PRURL, warning), nil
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
			"Run `git -C %s fetch origin %s` and accept again: %w", t.ID, branch, t.PRURL, quoted(s.Root), branch, err)
	}
	if n == 0 {
		return nil
	}
	left := fmt.Sprintf("%s has %d commit(s) that the PR's head (%.7s) does not have", branch, n, head.SHA)
	root := "git -C " + quoted(s.Root) + " "
	read := fmt.Sprintf("`%slog %.7s..%s`", root, head.SHA, branch)
	// The advice works in the task's worktree, which is made when it is gone.
	wt := m.WorktreePath(t.ID)
	in := "git -C " + quoted(wt) + " "
	var prepare []string
	if !m.Exists(t.ID) {
		prepare = []string{root + "worktree add " + quoted(wt) + " " + branch}
	}
	tip, err := m.Tip(t.ID)
	if err != nil {
		return fmt.Errorf("%s is not accepted, and nothing was merged: reading %s: %w", t.ID, branch, err)
	}
	// A name of its own for each tip, so that pasting the same advice again
	// stops at the branch and resets nothing.
	aside := fmt.Sprintf("orch-left/%s-%.7s", t.ID, tip)
	drop := chained(append(slices.Clone(prepare), root+"branch "+aside+" "+branch, in+"switch "+branch, in+"reset --keep "+head.SHA)...)
	if head.State == vcs.PRMerged {
		return fmt.Errorf("%s is not marked done: %s is already merged, but %s. Read them with %s. A merged PR takes no more "+
			"commits, so set them aside on %s (open a PR from that branch if you want them), and accept again:\n%s",
			t.ID, t.PRURL, left, read, aside, drop)
	}
	// A diverged branch's push is refused: its commits are replayed first.
	send := chained(root + "push origin " + branch)
	diverged := ""
	if m.Diverged(t.ID, head.SHA) {
		send = chained(append(slices.Clone(prepare), in+"switch "+branch, in+"merge --no-edit "+head.SHA, in+"push origin "+branch)...)
		diverged = fmt.Sprintf(", and %s has diverged from it: the head has commits the branch here does not", branch)
	}
	ways := fmt.Sprintf("To send them (a conflict stops it: resolve it, `git add` the files, finish the merge with `git commit --no-edit` in that worktree, and push), then let CI run and accept again:\n%s\n"+
		"To drop them, keeping them on %s, then accept again:\n%s", send, aside, drop)
	// Pushing publishes every commit, so they pass the guard first.
	blocked, _, err := GuardBranch(ctx, s.Root, head.SHA, "refs/heads/"+branch, s.Guard)
	if err != nil {
		return fmt.Errorf("%s is not accepted, and nothing was merged: %s, and checking them failed: %w", t.ID, left, err)
	}
	if len(blocked) > 0 {
		// A push publishes: with a secret in there, none is printed.
		secrets, _, err := GuardBranch(ctx, s.Root, head.SHA, "refs/heads/"+branch,
			config.Guard{Secrets: s.Guard.Secrets, Debug: "off", Protected: "off"})
		if err != nil || len(secrets) > 0 {
			ways = fmt.Sprintf("To drop them, keeping them here on %s, then accept again:\n%s", aside, drop)
		}
		return fmt.Errorf("%s is not accepted, and nothing was merged: %s%s, and the pre-PR guard (guard.* in config.yaml) found in them\n%s\n"+
			"A secret: take it out of the branch's history, not only its last commit, and rotate it; do not send it. "+
			"Anything else is yours to send once you have looked.\n%s",
			t.ID, left, diverged, indented(blocked), ways)
	}
	return fmt.Errorf("%s is not accepted, and nothing was merged: %s%s, so merging would leave them out. Read them with %s.\n%s",
		t.ID, left, diverged, read, ways)
}

// chained is commands as one sequence to paste: each runs only if the one
// before it worked.
func chained(commands ...string) string { return "    " + strings.Join(commands, " &&\n    ") }

// uncommittedWarning says that the task's worktree holds work no commit, and
// so no PR, has.
func (s Steer) uncommittedWarning(taskID string) string {
	m := worktree.NewManager(s.Root, false)
	if s.Root == "" || !m.Exists(taskID) {
		return ""
	}
	// The preview is the branch itself when nothing is pending.
	preview, err := m.Preview(taskID)
	if err != nil || preview == "refs/heads/"+m.BranchName(taskID) {
		return ""
	}
	return "\nwarning: " + m.WorktreePath(taskID) + " holds uncommitted work, which is not in the PR"
}

// quoted is s as one word of a shell command.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }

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
	// A task that blocked itself can still have its agent at work.
	if err := s.notDispatched(ctx, t.ID); err != nil {
		return "", err
	}
	if err := commentsWaiting(t); err != nil {
		return "", err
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
	pending := preview != "refs/heads/"+m.BranchName(t.ID)
	if _, err := s.guardLocal(ctx, m, t.ID, base, preview, pending, "nothing was changed"); err != nil {
		return "", err
	}
	if m.Exists(t.ID) {
		if err := worktree.RemoveAgentFiles(m.WorktreePath(t.ID)); err != nil {
			return "", fmt.Errorf("removing orch's files for the agent: %w", err)
		}
		if _, err := m.CommitPending(t.ID, t.ID+": orch auto-commit"); err != nil {
			return "", fmt.Errorf("committing %s's pending work: %w", t.ID, err)
		}
	}
	// What is merged is this commit, so this commit is what passes the guard:
	// a hook of the repository can change what was committed.
	tip, err := m.Tip(t.ID)
	if err != nil {
		return "", fmt.Errorf("reading %s: %w", m.BranchName(t.ID), err)
	}
	warning, err := s.guardLocal(ctx, m, t.ID, base, tip, false, "nothing was merged")
	if err != nil {
		return "", err
	}
	title, body := PRText(task)
	res, err := m.LandCommit(t.ID, base, tip, title+"\n\n"+body)
	if err != nil {
		return "", fmt.Errorf("merging %s into %s: %w", m.BranchName(t.ID), base, err)
	}
	if len(res.Conflicts) > 0 {
		return "", fmt.Errorf("%s conflicts with %s in %s; nothing was merged: send it back for its agent to resolve",
			m.BranchName(t.ID), base, strings.Join(res.Conflicts, ", "))
	}
	if t.Status != model.StatusDone {
		if err := s.Backend.Transition(ctx, t.ID, model.StatusDone, state.Note{Author: OperatorAuthor, Body: "accepted", Decision: "approved", Via: s.via()}); err != nil {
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
	if res.Kept {
		warning += "\nwarning: " + m.BranchName(t.ID) + " and its worktree are kept: they hold work that came after the check, which was not merged"
	}
	if res.Commit == "" {
		return fmt.Sprintf("%s accepted: nothing to merge, %s already has its work%s", t.ID, base, warning), nil
	}
	return fmt.Sprintf("%s accepted: merged into %s as %.7s%s", t.ID, base, res.Commit, warning), nil
}

// guardLocal is the pre-PR guard on commit, what local Accept is about to
// merge: its warnings, or the refusal, which says how a person who has looked
// merges it by hand. pending: the worktree has work to commit first.
func (s Steer) guardLocal(ctx context.Context, m *worktree.Manager, taskID, base, commit string, pending bool, undone string) (string, error) {
	from := ReviewBase(ctx, s.Root, s.Backend, taskID, "refs/heads/"+base)
	blocked, warned, err := GuardBranch(ctx, s.Root, from, commit, s.Guard)
	if err != nil {
		return "", err
	}
	branch := m.BranchName(taskID)
	if len(blocked) == 0 {
		if len(warned) == 0 {
			return "", nil
		}
		return "\nwarning: the pre-PR guard found, in " + branch + ":\n" + indented(warned), nil
	}
	// Merging publishes a secret as a push does: with one, no command is printed.
	secrets, _, err := GuardBranch(ctx, s.Root, from, commit,
		config.Guard{Secrets: s.Guard.Secrets, Debug: "off", Protected: "off"})
	if err != nil {
		return "", err
	}
	wt := m.WorktreePath(taskID)
	if len(secrets) > 0 {
		return "", fmt.Errorf("%s is not accepted, and %s: the pre-PR guard (guard.* in config.yaml) found\n%s\n"+
			"A secret: take it out of the history of %s (in %s), not only its last commit, rotate it, and accept again",
			taskID, undone, indented(blocked), branch, wt)
	}
	root := "git -C " + quoted(s.Root) + " "
	var steps []string
	if pending {
		in := "git -C " + quoted(wt) + " "
		// orch's notes to the agent are not the task's work.
		for _, name := range []string{CIFeedbackFile, worktree.PackageDiffFile} {
			if _, err := os.Stat(filepath.Join(wt, name)); err == nil {
				steps = append(steps, "rm "+quoted(filepath.Join(wt, name)))
			}
		}
		steps = append(steps, in+"add -A", in+"commit -m "+taskID)
	}
	steps = append(steps, root+"switch "+base, root+"diff --cached --quiet", root+"merge --squash "+branch, root+"commit -m "+taskID,
		"orch task set --id "+taskID+" --status done --project-root "+quoted(s.Root))
	// Only once the work is on the base; orch does not clean up after this.
	if m.Exists(taskID) {
		steps = append(steps, root+"worktree remove "+quoted(wt))
	}
	steps = append(steps, root+"branch -D "+branch)
	return "", fmt.Errorf("%s is not accepted, and %s: the pre-PR guard (guard.* in config.yaml) found\n%s\n"+
		"Take it out of the history of %s (in %s), not only its last commit, and accept again. "+
		"If you have looked at it and want it: change guard.* and accept again, or merge it by hand and mark the task done. "+
		"This stops at the first command that fails, and deletes nothing before the work is on %s:\n%s",
		taskID, undone, indented(blocked), branch, wt, base, chained(steps...))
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
	res, err := s.move(ctx, taskID, model.StatusTodo, "sent back by the operator", "sent_back", note)
	if err == nil {
		s.sentBack(ctx, taskID)
	}
	return res, err
}
