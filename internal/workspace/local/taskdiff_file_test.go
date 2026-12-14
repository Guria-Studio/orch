package local

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// sidesGit runs git in dir for a fixture and returns its trimmed stdout.
func sidesGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	full := append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)
	cmd := exec.CommandContext(ctx, "git", full...) // #nosec G204 -- the fixture's own arguments
	cmd.Dir = dir
	var out, errb capBuffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, errb.String())
	}
	return strings.TrimSpace(out.String())
}

func sidesWrite(t *testing.T, root, rel string, body []byte) {
	t.Helper()
	full := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// pngBytes starts like a PNG, NUL bytes included.
var pngBytes = []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01")

// sidesFixture is a project with a task worktree whose branch has one commit
// (the merge-base the tests pass): mod.txt, del.txt, old.txt, logo.png and a
// 2 MiB big.txt. It returns the project, its root, the worktree and that sha.
func sidesFixture(t *testing.T) (g tdG, proj, wt, base string) {
	t.Helper()
	roots, proj, wt := taskFixture(t)
	sidesWrite(t, wt, "mod.txt", []byte("base text\n"))
	sidesWrite(t, wt, "del.txt", []byte("to delete\n"))
	sidesWrite(t, wt, "old.txt", []byte("renamed body\n"))
	sidesWrite(t, wt, "logo.png", pngBytes)
	sidesWrite(t, wt, "big.txt", bytes.Repeat([]byte("a"), 2<<20))
	sidesGit(t, wt, "add", "-A")
	sidesGit(t, wt, "commit", "-q", "-m", "base")
	return newTD(roots), proj, wt, sidesGit(t, wt, "rev-parse", "HEAD")
}

func liveSource(wt string) workspace.TaskSource {
	return workspace.TaskSource{Kind: "worktree", Root: wt, Ref: "orch/T1"}
}

func TestTaskDiffSidesModified(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "mod.txt", []byte("uncommitted text\n"))
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: "mod.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base.Text != "base text\n" || got.Base.Missing || got.Head.Text != "uncommitted text\n" || got.Head.Missing {
		t.Errorf("sides = %+v; want the base text left and the worktree's right", got)
	}
}

func TestTaskDiffSidesAdded(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "add.txt", []byte("new\n"))
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "A", Path: "add.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	if !got.Base.Missing || got.Base.Text != "" || got.Head.Missing || got.Head.Text != "new\n" {
		t.Errorf("sides = %+v; want a missing left and the new text right", got)
	}
}

func TestTaskDiffSidesDeleted(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	if err := os.Remove(filepath.Join(wt, "del.txt")); err != nil {
		t.Fatal(err)
	}
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "D", Path: "del.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base.Text != "to delete\n" || got.Base.Missing || !got.Head.Missing || got.Head.Text != "" {
		t.Errorf("sides = %+v; want the old text left and a missing right", got)
	}
}

func TestTaskDiffSidesRenamedReadsOldPathOnTheLeft(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	if err := os.Rename(filepath.Join(wt, "old.txt"), filepath.Join(wt, "new.txt")); err != nil {
		t.Fatal(err)
	}
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "R", Path: "new.txt", OldPath: "old.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	if got.Base.Text != "renamed body\n" || got.Head.Text != "renamed body\n" {
		t.Errorf("sides = %+v; want the old path's text left and the new path's right", got)
	}
}

func TestTaskDiffSidesBranchReadsRightAtHead(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "mod.txt", []byte("committed text\n"))
	sidesGit(t, wt, "commit", "-q", "-a", "-m", "change")
	head := sidesGit(t, wt, "rev-parse", "HEAD")
	// The worktree moves on; a branch source must not see it.
	sidesWrite(t, wt, "mod.txt", []byte("dirty text\n"))
	src := workspace.TaskSource{Kind: "branch", Ref: "orch/T1"}
	got, err := g.taskDiffSides(proj, src, workspace.TaskDiffEntry{Status: "M", Path: "mod.txt"}, base, head)
	if err != nil {
		t.Fatal(err)
	}
	if got.Base.Text != "base text\n" || got.Head.Text != "committed text\n" {
		t.Errorf("sides = %+v; want base left and head's committed text right", got)
	}
}

func TestTaskDiffSidesBinary(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "logo.png", append(append([]byte{}, pngBytes...), 1, 2, 3))
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: "logo.png"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]workspace.DiffSide{"base": got.Base, "head": got.Head} {
		if !s.Binary || s.Text != "" || s.Missing {
			t.Errorf("%s = %+v; want Binary with no text", name, s)
		}
	}
}

func TestTaskDiffSidesTooLarge(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: "big.txt"}, base, "")
	if err != nil {
		t.Fatal(err)
	}
	for name, s := range map[string]workspace.DiffSide{"base": got.Base, "head": got.Head} {
		if !s.TooLarge || s.Text != "" || s.Binary || s.Missing {
			t.Errorf("%s = %+v; want TooLarge with no text", name, s)
		}
	}
}

// A file of exactly maxRead bytes is text; one byte more is too large, on the
// worktree side and on a git side.
func TestTaskDiffSidesCapBoundary(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "edge.txt", bytes.Repeat([]byte("e"), maxRead))
	sidesWrite(t, wt, "over.txt", bytes.Repeat([]byte("o"), maxRead+1))
	sidesGit(t, wt, "add", "-A")
	sidesGit(t, wt, "commit", "-q", "-m", "edges")
	head := sidesGit(t, wt, "rev-parse", "HEAD")

	for _, src := range []workspace.TaskSource{liveSource(wt), {Kind: "branch", Ref: "orch/T1"}} {
		h := ""
		if src.Kind == "branch" {
			h = head
		}
		edge, err := g.taskDiffSides(proj, src, workspace.TaskDiffEntry{Status: "A", Path: "edge.txt"}, base, h)
		if err != nil || edge.Head.TooLarge || len(edge.Head.Text) != maxRead {
			t.Errorf("%s edge: TooLarge=%v len=%d err=%v; want %d bytes of text", src.Kind, edge.Head.TooLarge, len(edge.Head.Text), err, maxRead)
		}
		over, err := g.taskDiffSides(proj, src, workspace.TaskDiffEntry{Status: "A", Path: "over.txt"}, base, h)
		if err != nil || !over.Head.TooLarge || over.Head.Text != "" {
			t.Errorf("%s over: %+v, %v; want TooLarge with no text", src.Kind, over.Head, err)
		}
	}
}

func TestTaskDiffSidesRefusesPaths(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	for _, bad := range []string{"../x", "a/../../x", "/etc/passwd", "", "-p", ".git/config", "a\x00b"} {
		_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: bad}, base, "")
		if code, params := workspace.CodeOf(err); code != "git.bad_path" || params["path"] != bad {
			t.Errorf("path %q: %v (%s %v); want git.bad_path naming it", bad, err, code, params)
		}
	}
	for _, bad := range []string{"../x", "/etc/passwd", "-p"} {
		e := workspace.TaskDiffEntry{Status: "R", Path: "mod.txt", OldPath: bad}
		_, err := g.taskDiffSides(proj, liveSource(wt), e, base, "")
		if code, params := workspace.CodeOf(err); code != "git.bad_path" || params["path"] != bad {
			t.Errorf("old path %q: %v (%s %v); want git.bad_path naming it", bad, err, code, params)
		}
	}
}

// What the page could send wrong, a status or a source, is refused coded.
func TestTaskDiffSidesRefusesStatusAndSourceCoded(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	for _, st := range []string{"", "X", "C", "??"} {
		_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: st, Path: "mod.txt"}, base, "")
		if code, params := workspace.CodeOf(err); code != "git.bad_status" || params["status"] != st {
			t.Errorf("status %q: %v (%s); want git.bad_status", st, err, code)
		}
	}
	_, err := g.taskDiffSides(proj, workspace.TaskSource{Kind: "none"}, workspace.TaskDiffEntry{Status: "M", Path: "mod.txt"}, base, base)
	if code, _ := workspace.CodeOf(err); code != "git.bad_source" {
		t.Errorf("a source of kind none: %v (%s); want git.bad_source", err, code)
	}
}

// A side git cannot show (a path not at that commit) is a coded error.
func TestTaskDiffSidesGitFailureIsCoded(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: "nowhere.txt"}, base, "")
	if code, params := workspace.CodeOf(err); code != "git.show_failed" || params["path"] != "nowhere.txt" {
		t.Errorf("a path not at the merge-base: %v (%s %v); want git.show_failed", err, code, params)
	}
}

// NFR-1: a symlink in the worktree that points outside it is not followed.
func TestTaskDiffSidesDoesNotFollowASymlinkOut(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	outside := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(outside, []byte("TOP SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(wt, "dir")); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"link.txt", "dir/secret.txt"} {
		got, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "A", Path: rel}, base, "")
		if strings.Contains(got.Head.Text, "TOP SECRET") {
			t.Errorf("%s: read %q from outside the worktree", rel, got.Head.Text)
		}
		if code, params := workspace.CodeOf(err); code != "git.outside_worktree" || params["path"] != rel {
			t.Errorf("%s: %v (%s %v); want git.outside_worktree naming it", rel, err, code, params)
		}
	}
}

// A worktree path that is not a regular file is refused coded; a FIFO is
// refused at once, not waited on for a writer.
func TestTaskDiffSidesRefusesNonRegularCoded(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	if err := os.Mkdir(filepath.Join(wt, "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(wt, "pipe"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"sub", "pipe"} {
		_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "A", Path: rel}, base, "")
		if code, params := workspace.CodeOf(err); code != "git.not_regular" || params["path"] != rel {
			t.Errorf("%s: %v (%s %v); want git.not_regular naming it", rel, err, code, params)
		}
	}
}

func TestTaskDiffSidesRefusesBadShas(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	e := workspace.TaskDiffEntry{Status: "M", Path: "mod.txt"}
	for _, bad := range []string{"", "HEAD", "zz23456789abcdef0123456789abcdef01234567", "--output=x", base + "0"} {
		_, err := g.taskDiffSides(proj, liveSource(wt), e, bad, "")
		if c := (*workspace.Coded)(nil); !errors.As(err, &c) || c.Code != "git.bad_ref" {
			t.Errorf("mergeBase %q: %v; want git.bad_ref", bad, err)
		}
		src := workspace.TaskSource{Kind: "branch", Ref: "orch/T1"}
		_, err = g.taskDiffSides(proj, src, e, base, bad)
		if c := (*workspace.Coded)(nil); !errors.As(err, &c) || c.Code != "git.bad_ref" {
			t.Errorf("head %q: %v; want git.bad_ref", bad, err)
		}
	}
}

// A binary file over maxRead is both, on the worktree side and on a git side:
// the NUL does not hide the cap.
func TestTaskDiffSidesLargeBinaryReportsBoth(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	sidesWrite(t, wt, "big.bin", append([]byte{0}, bytes.Repeat([]byte("a"), maxRead+10)...))
	sidesGit(t, wt, "add", "-A")
	sidesGit(t, wt, "commit", "-q", "-m", "big binary")
	head := sidesGit(t, wt, "rev-parse", "HEAD")
	for _, c := range []struct {
		src  workspace.TaskSource
		head string
	}{{liveSource(wt), ""}, {workspace.TaskSource{Kind: "branch", Ref: "orch/T1"}, head}} {
		got, err := g.taskDiffSides(proj, c.src, workspace.TaskDiffEntry{Status: "A", Path: "big.bin"}, base, c.head)
		if err != nil {
			t.Fatalf("%s: %v", c.src.Kind, err)
		}
		if s := got.Head; !s.Binary || !s.TooLarge || s.Text != "" {
			t.Errorf("%s head = %+v; want Binary and TooLarge with no text", c.src.Kind, s)
		}
	}
}

// waitReadsIdle takes every worktree read slot and gives them back, so a test
// starts once the reads an earlier test left behind have returned.
func waitReadsIdle(t *testing.T) {
	t.Helper()
	for range cap(worktreeReads) {
		worktreeReads <- struct{}{}
	}
	for range cap(worktreeReads) {
		<-worktreeReads
	}
}

// swapWorktreeRead installs read and ctx for the test and puts the real ones
// back afterwards, once every read it started has returned.
func swapWorktreeRead(t *testing.T, read func(*GitService, context.Context, string, string) (workspace.DiffSide, error), ctx func() (context.Context, context.CancelFunc)) {
	t.Helper()
	waitReadsIdle(t)
	oldRead, oldCtx := readWorktree, worktreeReadContext
	readWorktree, worktreeReadContext = read, ctx
	t.Cleanup(func() {
		readWorktree, worktreeReadContext = oldRead, oldCtx
		waitReadsIdle(t)
	})
}

// A worktree read is given up on when its context ends, with a coded
// timeout, and the read itself gets that context: it is told to stop.
func TestTaskDiffSidesWorktreeReadGetsTheContext(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	started, stopped := make(chan struct{}), make(chan error, 1)
	swapWorktreeRead(t, func(_ *GitService, rctx context.Context, _, _ string) (workspace.DiffSide, error) {
		close(started)
		<-rctx.Done()
		stopped <- rctx.Err()
		return workspace.DiffSide{}, rctx.Err()
	}, func() (context.Context, context.CancelFunc) { return ctx, cancel })

	errc := make(chan error, 1)
	go func() {
		_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "A", Path: "mod.txt"}, base, "")
		errc <- err
	}()
	<-started
	cancel() // the deadline, as the test controls it
	if code, params := workspace.CodeOf(<-errc); code != "git.read_timeout" || params["path"] != "mod.txt" {
		t.Errorf("a read past its deadline: code %q %v; want git.read_timeout naming the file", code, params)
	}
	if err := <-stopped; !errors.Is(err, context.Canceled) {
		t.Errorf("the read saw %v; want its context cancelled", err)
	}
}

// Reads stuck where the context cannot reach them (read(2) on a dead mount)
// hold their slots: once maxWorktreeReads are stuck, the next call times out
// without starting another, and the slots come back when the reads return.
func TestTaskDiffSidesStuckReadsAreBounded(t *testing.T) {
	g, _, wt, _ := sidesFixture(t)
	release := make(chan struct{})
	started := make(chan struct{}, maxWorktreeReads+1)
	var calls atomic.Int32
	swapWorktreeRead(t, func(*GitService, context.Context, string, string) (workspace.DiffSide, error) {
		calls.Add(1)
		started <- struct{}{}
		<-release // ignores its context, as a read stuck in the kernel does
		return workspace.DiffSide{}, nil
	}, nil)
	released := false
	t.Cleanup(func() {
		if !released {
			close(release)
		}
	})

	for range maxWorktreeReads {
		ctx, cancel := context.WithCancel(context.Background())
		worktreeReadContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
		errc := make(chan error, 1)
		go func() { _, err := g.worktreeSide(wt, "mod.txt"); errc <- err }()
		<-started
		cancel()
		if code, _ := workspace.CodeOf(<-errc); code != "git.read_timeout" {
			t.Fatalf("a stuck read: code %q; want git.read_timeout", code)
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	worktreeReadContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
	if _, err := g.worktreeSide(wt, "mod.txt"); err == nil {
		t.Fatal("a read past every slot succeeded")
	} else if code, _ := workspace.CodeOf(err); code != "git.read_timeout" {
		t.Errorf("a read past every slot: code %q; want git.read_timeout", code)
	}
	if n := calls.Load(); n != maxWorktreeReads {
		t.Errorf("%d reads started; want %d, none past the bound", n, maxWorktreeReads)
	}

	close(release)
	released = true
	readWorktree = func(*GitService, context.Context, string, string) (workspace.DiffSide, error) { return workspace.DiffSide{Text: "ok"}, nil }
	worktreeReadContext = func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) }
	if side, err := g.worktreeSide(wt, "mod.txt"); err != nil || side.Text != "ok" {
		t.Errorf("after the stuck reads returned: %+v, %v; want a slot and the read", side, err)
	}
}

// The real read stops at its context between chunks: a context that ends
// mid-file yields a coded timeout and no text.
func TestReadWorktreeFileStopsWhenItsContextEnds(t *testing.T) {
	g, _, wt, _ := sidesFixture(t)
	sidesWrite(t, wt, "edge.txt", bytes.Repeat([]byte("e"), maxRead))
	for _, ctx := range []context.Context{expiredCtx(), &endsAfter{Context: context.Background(), left: 4}} {
		side, err := g.readWorktreeFile(ctx, wt, "edge.txt")
		if code, params := workspace.CodeOf(err); code != "git.read_timeout" || params["path"] != "edge.txt" || side.Text != "" {
			t.Errorf("%T: %+v, %v (%s); want git.read_timeout and no text", ctx, side, err, code)
		}
	}
}

func expiredCtx() context.Context {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	return ctx
}

// endsAfter is a context whose Err turns to Canceled after left calls: a
// deadline that passes part way through a read, with no clock.
type endsAfter struct {
	context.Context
	left int
}

func (c *endsAfter) Err() error {
	if c.left <= 0 {
		return context.Canceled
	}
	c.left--
	return nil
}

// A failed Stat is reported as a failed read, not as "not a regular file",
// and keeps its cause and the path; the page still gets only the code.
func TestTaskDiffSidesStatFailureKeepsItsCause(t *testing.T) {
	g, proj, wt, base := sidesFixture(t)
	old := statWorktreeFile
	statWorktreeFile = func(*os.File) (os.FileInfo, error) {
		return nil, &os.PathError{Op: "fstat", Path: "mod.txt", Err: syscall.EIO}
	}
	t.Cleanup(func() { statWorktreeFile = old })
	_, err := g.taskDiffSides(proj, liveSource(wt), workspace.TaskDiffEntry{Status: "M", Path: "mod.txt"}, base, "")
	if code, params := workspace.CodeOf(err); code != "git.read_failed" || params["path"] != "mod.txt" {
		t.Errorf("a failed stat: %v (%s %v); want git.read_failed naming the file", err, code, params)
	}
	if !errors.Is(err, syscall.EIO) || !strings.Contains(err.Error(), "mod.txt") {
		t.Errorf("a failed stat: %v; want the path and the EIO cause", err)
	}
	if b, jerr := json.Marshal(&err); jerr != nil || string(b) != `{"code":"git.read_failed","params":{"path":"mod.txt"}}` {
		t.Errorf("as Wails sends it: %s, %v; want only the code and params", b, jerr)
	}
}
