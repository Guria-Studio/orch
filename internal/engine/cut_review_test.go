package engine

// What the review of the cut asked for (F29.6): an agent that is working is
// not cut, and one that is cut leaves nothing running.

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// deaf is a perl program that writes its pid to the file named by its first
// argument, ignores SIGTERM and sleeps; own=true in a process group of its
// own, as pi starts every command.
func deaf(own bool) string {
	group := ""
	if own {
		group = "setpgrp(0,0); "
	}
	return `perl -e '` + group + `$SIG{TERM}="IGNORE"; open F,">",$ARGV[0]; print F $$; close F; sleep 60'`
}

// pidIn waits for the pid a child of the test's agent wrote to path.
func pidIn(t *testing.T, path string) int {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		if raw, err := os.ReadFile(path); err == nil {
			if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil {
				t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) }) // started by this test
				return pid
			}
		}
		select {
		case <-deadline:
			t.Fatalf("no pid in %s", path)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// running says pid is a process that has not exited.
func running(t *testing.T, pid int) bool {
	t.Helper()
	all, err := listProcs()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range all {
		if p.PID == pid {
			return !p.Zombie
		}
	}
	return false
}

func needPerl(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("perl"); err != nil {
		t.Skip("perl is not installed")
	}
}

// A command in a group of its own is the agent's work: its CPU counts.
func TestTheSampleSeesABusyChildInItsOwnGroup(t *testing.T) {
	needPerl(t)
	cmd := exec.Command("sh", "-c", `perl -e 'setpgrp(0,0); 1 while 1' & echo $!; wait`)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	buf := make([]byte, 32)
	n, err := out.Read(buf)
	if err != nil {
		t.Fatal(err)
	}
	child, err := strconv.Atoi(strings.TrimSpace(string(buf[:n])))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = syscall.Kill(child, syscall.SIGKILL)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	deadline := time.After(20 * time.Second)
	for {
		st, err := readProcGroup(cmd.Process.Pid)
		if err != nil {
			t.Fatal(err)
		}
		if st.Procs == 2 && st.CPU > 100*time.Millisecond {
			return
		}
		select {
		case <-deadline:
			t.Fatalf("sample = %+v, want the shell and the CPU of its child", st)
		case <-time.After(50 * time.Millisecond):
		}
	}
}

func TestAnAgentIsNotCutForSilence(t *testing.T) {
	stalls := func(t *testing.T, f *reapFixture) {
		t.Helper()
		if got := f.backend.eventTypes("C-1"); got[len(got)-1] != EventAgentStalled {
			t.Errorf("events = %v, want the silence reported", got)
		}
	}
	t.Run("on the first look after the log grew", func(t *testing.T) {
		f := cutSmall(t)
		e := f.startQuiet(t)
		now := time.Now()
		look(f, now)
		say(t, e, toolLine("a", "make"))
		look(f, now.Add(watchInterval))
		// The loop was held: one look, and nothing to compare it with.
		look(f, now.Add(11*time.Minute))
		if e.cut != nil {
			t.Fatalf("cut on one look: %s", e.cut.reason)
		}
		look(f, now.Add(11*time.Minute+watchInterval))
		if e.cut == nil {
			t.Error("not cut at the second")
		}
		f.drain(t)
	})
	t.Run("before the model's first output", func(t *testing.T) {
		f := cutSmall(t)
		e := f.startQuiet(t)
		say(t, e, `{"type":"system","subtype":"init"}`+"\n",
			`{"type":"message_start","message":{"role":"assistant","content":[]}}`+"\n")
		silenceFor(f, time.Hour)
		if e.cut != nil {
			t.Fatalf("cut: %s", e.cut.reason)
		}
		stalls(t, f)
	})
	t.Run("with watch.liveness off", func(t *testing.T) {
		f := cutSmall(t)
		f.s.Opts.Cfg.Watch.Liveness = false
		e := f.start(t)
		silenceFor(f, time.Hour)
		if e.cut != nil {
			t.Fatalf("cut: %s", e.cut.reason)
		}
		stalls(t, f)
		// A loop is told by its calls.
		f.s.lastWatch = time.Time{} // the looks above were an hour ahead
		repeats(t, f, e, sameCall, nil)
		if e.cut == nil || e.cut.cause != causeLooping {
			t.Error("a loop is not cut")
		}
		f.drain(t)
	})
}

// A slow model computes in its server's process, so its agent looks idle: it
// gets twice the time, and the event says so at the first.
func TestOnARouteWithItsServerASilenceIsCutAtTwiceTheTime(t *testing.T) {
	f := cutSmall(t)
	small := f.s.Routes["claude/opus"]
	small.Server = strp("http://127.0.0.1:11434/v1")
	f.s.Routes["claude/opus"] = small
	f.s.probe = func(context.Context, string) error { return nil }
	f.s.serverState(*small.Server).upAt = time.Now()
	e := f.start(t)
	now := time.Now()
	look(f, now)
	look(f, now.Add(watchInterval))
	look(f, now.Add(11*time.Minute))
	if e.cut != nil {
		t.Fatalf("cut at stall_after_s: %s", e.cut.reason)
	}
	told := ""
	f.backend.mu.Lock()
	for _, ev := range f.backend.events {
		if ev.eventType == EventAgentStalled && ev.extra["cut_after_s"] == 1200 {
			told, _ = ev.extra["reason"].(string)
		}
	}
	f.backend.mu.Unlock()
	if !strings.Contains(told, "cuts it only after 20m0s") {
		t.Errorf("the stall says %q", told)
	}
	look(f, now.Add(21*time.Minute))
	if e.cut == nil {
		t.Fatal("not cut after twice the time")
	}
	f.drain(t)
}

// Children that ignore SIGTERM, in the agent's group and outside it, are gone
// when the task is handed over, though the CLI itself left at once.
func TestACutLeavesNothingRunning(t *testing.T) {
	needPerl(t)
	f := cutSmall(t)
	dir := f.fakeDir
	write(t, filepath.Join(dir, "C-1.sh"), deaf(false)+` "`+dir+`/same.pid" >/dev/null 2>&1 &
`+deaf(true)+` "`+dir+`/own.pid" >/dev/null 2>&1 &
`+sleeper)
	f.start(t)
	same, own := pidIn(t, filepath.Join(dir, "same.pid")), pidIn(t, filepath.Join(dir, "own.pid"))
	silence(f)
	f.drain(t)
	f.wantHandover(t, causeStalled)
	if running(t, same) || running(t, own) {
		t.Errorf("handed over with children alive: same group %v, own group %v", running(t, same), running(t, own))
	}
}

// A pid used again since the cut is someone else's process.
func TestEndingACutAgentTouchesOnlyTheProcessesItListed(t *testing.T) {
	child := exec.Command("sleep", "600")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = child.Process.Kill()
		_ = child.Wait()
	})
	pid := child.Process.Pid
	all, err := listProcs()
	if err != nil {
		t.Fatal(err)
	}
	var is procInfo
	for _, p := range all {
		if p.PID == pid {
			is = p
		}
	}
	if is.Start == "" {
		t.Fatalf("no start time for %d", pid)
	}
	// An agent whose pid no process has, so no group is taken for its own.
	end := func(start string) {
		sp := &Spawned{PID: 1 << 30}
		sp.cut.Store(&cutProcs{at: []procInfo{{PID: pid, Start: start}}, list: listProcs})
		if left := sp.endCut(); len(left) != 0 {
			t.Errorf("left %v", left)
		}
	}
	end("another time")
	if !running(t, pid) {
		t.Fatal("ended a process whose start time is not the listed one")
	}
	end(is.Start)
	if running(t, pid) {
		t.Error("the listed process is still running")
	}
}

// A process SIGKILL does not end keeps the task from the next agent. No test
// can make one, so the list goes on naming a child that has been killed.
func TestACutWhoseProcessWillNotDieIsNotHandedOver(t *testing.T) {
	ghost := exec.Command("sleep", "600")
	if err := ghost.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = ghost.Process.Kill()
		_ = ghost.Wait()
	})
	f := cutSmall(t)
	e := f.start(t)
	f.s.procList = func() ([]procInfo, error) {
		all, err := listProcs()
		return append([]procInfo{{PID: ghost.Process.Pid, PPID: e.Spawned.PID, Start: "x"}}, all...), err
	}
	// listProcs has the child too, under its real start time: the first entry
	// of a pid wins, as it does in agentProcs.
	silence(f)
	f.drain(t)
	f.wantBlockedWithoutHandover(t)
	if got := f.failReason(); !strings.Contains(got, "cut by orch") || !strings.Contains(got, "survived SIGKILL") {
		t.Errorf("reason = %q", got)
	}
}

const lockIt = `echo x > left.txt; touch "$(git rev-parse --git-dir)/index.lock"; `

func TestTheIndexLockACutAgentLeftIsRemoved(t *testing.T) {
	f := leavesWork(t, lockIt+sleeper)
	cutting(f)
	f.start(t)
	silence(f)
	f.drain(t)
	f.wantHandover(t, causeStalled)
	f.wantKeptWork(t)
}

// A lock older than the attempt is not the agent's to lose, and the block
// says orch cut it.
func TestAnOlderIndexLockStaysAndTheBlockSaysTheAgentWasCut(t *testing.T) {
	f := leavesWork(t, lockIt+`touch -t 200001010000 "$(git rev-parse --git-dir)/index.lock"; `+sleeper)
	cutting(f)
	e := f.start(t)
	silence(f)
	f.drain(t)
	f.wantBlockedWithoutHandover(t)
	if got := f.failReason(); !strings.HasPrefix(got, "cut by orch: silent for 11m0s; ") || !strings.Contains(got, "could not be committed") {
		t.Errorf("reason = %q", got)
	}
	if out, err := exec.Command("git", "-C", e.Dispatch.Cwd, "rev-parse", "--absolute-git-dir").Output(); err != nil {
		t.Fatal(err)
	} else if _, err := os.Stat(filepath.Join(strings.TrimSpace(string(out)), "index.lock")); err != nil {
		t.Errorf("the lock is gone: %v", err)
	}
}

// A signal drains a run with a cut in flight: the attempt ends, is handed
// over, and nothing new starts. A second one does not leave the cut's
// processes behind either.
func TestASignalWithACutInFlight(t *testing.T) {
	needPerl(t)
	for name, signals := range map[string]int{"drain": 1, "twice": 2} {
		t.Run(name, func(t *testing.T) {
			f := newRunnerFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
				map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{})
			smallRoutes(f.reapFixture)
			cutting(f.reapFixture)
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), deaf(true)+` "`+f.fakeDir+`/own.pid" >/dev/null 2>&1 &
`+sleeper)
			f.start(t)
			own := pidIn(t, filepath.Join(f.fakeDir, "own.pid"))
			silence(f.reapFixture)
			for range signals {
				f.signals <- syscall.SIGINT
			}
			if code := f.runWithin(t, 60*time.Second); code != ExitInterrupted {
				t.Errorf("exit code = %d, want %d", code, ExitInterrupted)
			}
			f.wantHandover(t, causeStalled)
			if running(t, own) || f.s.Dispatched() != 1 {
				t.Errorf("child running %v, %d dispatched", running(t, own), f.s.Dispatched())
			}
		})
	}
}

// openPick leaves a cherry-pick open in the worktree. Whatever orch does with it
// before a hand-over, the cut agent's lock is gone by then.
const openPick = `git rev-parse HEAD > "$(git rev-parse --git-dir)/CHERRY_PICK_HEAD"; `

func TestTheLockOfACutAgentGoesBeforeItsOpenOperationIsUndone(t *testing.T) {
	f := leavesWork(t, openPick+lockIt+sleeper)
	cutting(f)
	f.start(t)
	silence(f)
	f.drain(t)
	f.wantHandover(t, causeStalled)
}

// A rebase stopped on a commit the branch already has is clean and on a
// detached HEAD: the cut takes the open operation's path, so the work is set
// aside whole, and the hand-over stays the cut's.
func TestACutInTheMiddleOfARebaseSetsTheWorkAsideAndHandsOver(t *testing.T) {
	f := leavesWork(t, `g(){ git -c user.name=a -c user.email=a@b "$@"; }; echo 1 > one; g add -A; g commit -qm one; echo 2 > two; g add -A; g commit -qm two
GIT_SEQUENCE_EDITOR="perl -pi -e 's/^pick/edit/ if \$. == 1'" g rebase -q -i HEAD~2; `+sleeper)
	needPerl(t)
	cutting(f)
	e := f.start(t)
	wt, root := e.Dispatch.Cwd, f.s.Opts.Cwd
	silence(f)
	f.drain(t)

	f.wantHandover(t, causeStalled)
	if got := f.handedOver()[0]["reason"]; got != "cut by orch: silent for 11m0s" {
		t.Errorf("reason = %v", got)
	}
	if left := f.s.retryWorktree["C-1"]; left != "" || !f.s.setAside["C-1"] {
		t.Errorf("next agent's worktree = %q, set aside %v: want it to start from the base", left, f.s.setAside["C-1"])
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Errorf("the worktree is still there: %v", err)
	}
	kept := gitText(t, root, "for-each-ref", "--format=%(refname)", "refs/heads/orch/")
	for _, ref := range strings.Fields(kept) {
		if strings.Contains(ref, worktree.SalvageMarker) && strings.Contains(gitText(t, root, "ls-tree", "-r", "--name-only", ref), "two") {
			return
		}
	}
	t.Errorf("no salvage branch holds the second commit's file: %q", kept)
}
