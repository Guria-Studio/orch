package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const goodSha = "0123456789abcdef0123456789abcdef01234567"

// capBuffer keeps the first 4 KiB a process prints and drops the rest, saying
// so: a test's git output is for the failure message, not for memory.
type capBuffer struct {
	b         bytes.Buffer
	truncated bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	const limit = 4 << 10
	if room := limit - c.b.Len(); len(p) > room {
		c.b.Write(p[:max(room, 0)])
		c.truncated = true
	} else {
		c.b.Write(p)
	}
	return len(p), nil
}

func (c *capBuffer) String() string {
	if c.truncated {
		return c.b.String() + "\n[output truncated]"
	}
	return c.b.String()
}

// setConfig writes the project's .orchestrator/config.yaml.
func setConfig(t *testing.T, proj, body string) {
	t.Helper()
	path := filepath.Join(proj, ".orchestrator", "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTaskSourceLiveWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	src := newGit(p).TaskSource(proj, "T1")
	if src.Kind != "worktree" || src.Root != wt || src.Ref != "orch/T1" || src.Error != "" || src.ErrorCode != "" {
		t.Errorf("TaskSource = %+v; want a worktree at %s on orch/T1", src, wt)
	}
}

func TestTaskSourceLegacyWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	g := newGit(p)
	// Move the worktree to the legacy layout <P>/.worktrees/T1.
	legacy := filepath.Join(proj, ".worktrees", "T1")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o750); err != nil {
		t.Fatal(err)
	}
	// A deadline on the process and a cap on what it may print: a stuck git
	// fails this test instead of holding the suite.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	mv := exec.CommandContext(ctx, "git", "worktree", "move", wt, legacy) // #nosec G204 -- the fixture's own temp paths
	mv.Dir = proj
	var out capBuffer
	mv.Stdout, mv.Stderr = &out, &out
	if err := mv.Run(); err != nil {
		t.Fatalf("git worktree move: %v\n%s", err, out.String())
	}
	src := g.TaskSource(proj, "T1")
	if src.Kind != "worktree" || src.Root != legacy {
		t.Errorf("TaskSource = %+v; want a worktree at %s", src, legacy)
	}
}

func TestTaskSourceNoWorktreeIsNone(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	src := newGit(p).TaskSource(proj, "T2")
	if src.Kind != "none" || src.ErrorCode != "git.task_no_source" || src.Params["task"] != "T2" || src.Error == "" {
		t.Errorf("TaskSource = %+v; want none with git.task_no_source {task: T2}", src)
	}
}

func TestTaskSourceRefusesProjects(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)

	if src := g.TaskSource(filepath.Join(filepath.Dir(proj), "elsewhere"), "T1"); src.Kind != "none" || src.ErrorCode != "files.not_added" {
		t.Errorf("a folder that was not added: %+v", src)
	}

	// Added, but no orch project: no tasks.json, so not in the portfolio's projects.
	plain, root := addedFolder(t, map[string]string{"a.txt": "x"})
	if src := newGit(plain).TaskSource(root, "T1"); src.Kind != "none" || src.ErrorCode != "files.not_added" {
		t.Errorf("a folder that is no orch project: %+v", src)
	}
}

func TestTaskSourceRefusesBadTaskIDs(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	for _, id := range []string{"../x", "-p", "a.lock", "", "a/b", "a..b"} {
		src := g.TaskSource(proj, id)
		if src.Kind != "none" || src.ErrorCode != "git.bad_task_id" || src.Params["task"] != id {
			t.Errorf("task %q: %+v; want git.bad_task_id", id, src)
		}
	}
}

func TestTaskSourceBaseBranch(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	g := newGit(p)
	for _, bad := range []string{"a..b", "-x", "a//b", "a@{1}", "main.lock", "a/", "a b", "a/b.lock"} {
		setConfig(t, proj, "dispatch:\n  base_branch: \""+bad+"\"\n")
		src := g.TaskSource(proj, "T1")
		if src.ErrorCode != "git.bad_ref" || src.Params["ref"] != bad || src.Kind != "none" {
			t.Errorf("base %q: %+v; want git.bad_ref", bad, src)
		}
	}
	setConfig(t, proj, "dispatch:\n  base_branch: desktop/wails-ide\n")
	if src := g.TaskSource(proj, "T1"); src.Error != "" || src.Kind != "worktree" || src.Root != wt {
		t.Errorf("desktop/wails-ide: %+v; want accepted", src)
	}
}

func TestTaskDiffResolvesAndDelegates(t *testing.T) {
	g, proj, wt := listFixture(t) // a project with a base branch to compare against

	list := g.TaskDiff(proj, "T1")
	if list.Source.Kind != "worktree" || list.Source.Root != wt || list.Error != "" || list.Files == nil || len(list.Files) != 0 {
		t.Errorf("TaskDiff = %+v; want the worktree and an empty, non-nil list", list)
	}

	for _, id := range []string{"../x", "T2"} {
		list = g.TaskDiff(proj, id)
		if list.Error == "" || list.ErrorCode == "" || list.Source.Kind != "none" || list.Files == nil {
			t.Errorf("TaskDiff %q = %+v; want the source's error carried", id, list)
		}
	}
}

func TestTaskDiffFileChecksShas(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	e := TaskDiffEntry{Status: "M", Path: "tasks.json"}

	for _, mb := range []string{"", "abc123", "zz23456789abcdef0123456789abcdef01234567", goodSha + "0", "-p"} {
		if _, err := g.TaskDiffFile(proj, "T1", e, mb, ""); err == nil {
			t.Errorf("mergeBase %q accepted", mb)
		} else if code, _ := codeOf(err); code == "" {
			t.Errorf("mergeBase %q: error %v has no code", mb, err)
		}
	}
	for _, head := range []string{"abc123", "zz23456789abcdef0123456789abcdef01234567", "--output=x", goodSha + "0"} {
		if _, err := g.TaskDiffFile(proj, "T1", e, goodSha, head); err == nil {
			t.Errorf("head %q accepted", head)
		} else if code, _ := codeOf(err); code == "" {
			t.Errorf("head %q: error %v has no code", head, err)
		}
	}

	// A full sha for mergeBase passes the check, with an empty head (live) or a
	// full one, sha-1 or sha-256. No such object is in the repo, so git show
	// runs and fails: git.show_failed, not a bad ref.
	for _, head := range []string{"", goodSha, strings.ToUpper(goodSha), goodSha + "0123456789abcdef01234567"} {
		_, err := g.TaskDiffFile(proj, "T1", e, goodSha, head)
		if code, _ := codeOf(err); code != "git.show_failed" {
			t.Errorf("head %q: %v (code %q); want git.show_failed from git show", head, err, code)
		}
	}
}

func TestTaskDiffFileReresolvesTheSource(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	e := TaskDiffEntry{Status: "M", Path: "tasks.json"}

	for id, code := range map[string]string{"../x": "git.bad_task_id", "T2": "git.task_no_source"} {
		_, err := g.TaskDiffFile(proj, id, e, goodSha, "")
		if got, _ := codeOf(err); got != code {
			t.Errorf("task %q: %v (code %q); want %s", id, err, got, code)
		}
	}
	if _, err := g.TaskDiffFile(filepath.Join(filepath.Dir(proj), "elsewhere"), "T1", e, goodSha, ""); err == nil {
		t.Error("a folder that was not added was accepted")
	}
}
