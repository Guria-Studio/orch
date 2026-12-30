package engine

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/base64"
	"fmt"
	image_ "image"
	"image/png"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// guardedWork runs the pre-PR guard over what an agent committed in its
// worktree, and pushes it when the guard lets it through. It returns the
// outcome and what origin then holds of the task's branch.
func guardedWork(t *testing.T, sandboxed bool, agent func(wt string, git func(...string))) (Outcome, string) {
	t.Helper()
	base := t.TempDir()
	root, origin := filepath.Join(base, "app"), filepath.Join(base, "origin.git")
	run := func(dir string, args ...string) string {
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return string(out)
	}
	run(base, "init", "-q", "--bare", "-b", "main", origin)
	run(base, "init", "-q", "-b", "main", root)
	run(root, "config", "user.email", "t@example.com")
	run(root, "config", "user.name", "t")
	put(t, filepath.Join(root, "a"), "a\n")
	run(root, "add", "-A")
	run(root, "commit", "-qm", "i")
	run(root, "remote", "add", "origin", origin)
	run(root, "push", "-q", "origin", "main")

	m := worktree.NewManager(root, true)
	m.Sandboxed = sandboxed
	w := NewWorktreeManager(m)
	f, _, _, _ := prFixture(t)
	f.s.Worktree = w
	f.s.Opts.WorktreeMode = true
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block", Debug: "warn"}
	f.s.Opts.Cfg.Dispatch.Sandbox = sandboxed
	wt, _, err := m.Create("T1", "main")
	if err != nil {
		t.Fatal(err)
	}
	agent(wt, func(args ...string) { run(wt, args...) })

	var out Outcome
	out.Result.Success = true
	var d Dispatch
	d.Req.TaskID, d.Cwd = "T1", wt
	f.s.guardOutcome(d, &out)
	if out.NotCommitted != "" || out.GuardBlock != "" {
		return out, ""
	}
	if err := f.s.push(context.Background(), w, "T1", "claude"); err != nil {
		t.Fatal(err)
	}
	return out, run(origin, "log", "-p", "--text", "orch/T1")
}

func put(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The guard reads HEAD and the push sends the branch, so a worktree left at an
// earlier commit of its branch is not published.
func TestTheGuardReadsWhatIsPushed(t *testing.T) {
	for _, tc := range []struct {
		name    string
		then    []string // the agent's last git command
		blocked bool     // by the guard; else orch refuses the worktree
	}{
		{"on the branch", nil, true},
		{"detached at the tip", []string{"checkout", "-q", "--detach"}, true},
		{"detached at an earlier commit", []string{"checkout", "-q", "--detach", "HEAD~1"}, false},
	} {
		for _, sandboxed := range []bool{false, true} {
			out, pushed := guardedWork(t, sandboxed, func(wt string, git func(...string)) {
				put(t, filepath.Join(wt, "leak.txt"), "token="+guardFakeToken+"\n")
				git("add", "-A")
				git("commit", "-qm", "work")
				if tc.then != nil {
					git(tc.then...)
				}
			})
			if strings.Contains(pushed, guardFakeToken) {
				t.Errorf("%s, sandbox %v: the token was pushed", tc.name, sandboxed)
			}
			if tc.blocked && out.GuardBlock == "" {
				t.Errorf("%s, sandbox %v: not blocked by the guard, NotCommitted %q", tc.name, sandboxed, out.NotCommitted)
			}
			if !tc.blocked && !strings.Contains(out.NotCommitted, "git switch orch/T1") {
				t.Errorf("%s, sandbox %v: NotCommitted = %q, want it to say what to do", tc.name, sandboxed, out.NotCommitted)
			}
		}
	}
}

// A file git takes for binary is read all the same.
func TestTheGuardReadsFilesMarkedBinary(t *testing.T) {
	for _, tc := range []struct {
		name  string
		files map[string]string
	}{
		{"a plain file", map[string]string{"leak.txt": ""}},
		{"marked -diff", map[string]string{"leak.txt": "", ".gitattributes": "leak.txt -diff\n"}},
		{"marked binary below", map[string]string{"x/leak.txt": "", "x/.gitattributes": "* binary\n"}},
		{"a NUL byte", map[string]string{"leak.txt": "\x00\n"}},
	} {
		// The token is in the commits and, in the second round, taken out of
		// the net diff by a later one.
		for _, removed := range []bool{false, true} {
			out, pushed := guardedWork(t, true, func(wt string, git func(...string)) {
				leak := ""
				for name, content := range tc.files {
					if strings.HasSuffix(name, "leak.txt") {
						leak, content = name, content+"token="+guardFakeToken+"\n"
					}
					put(t, filepath.Join(wt, name), content)
				}
				git("add", "-A")
				git("commit", "-qm", "work")
				if removed {
					git("rm", "-q", leak)
					git("commit", "-qm", "take it out")
				}
			})
			if out.GuardBlock == "" || pushed != "" {
				t.Errorf("%s, removed %v: the guard did not block it", tc.name, removed)
			}
		}
	}
}

// The control: ordinary binaries and a lock file are no finding.
func TestTheGuardTakesOrdinaryBinaries(t *testing.T) {
	var image, archive bytes.Buffer
	img := image_.NewRGBA(image_.Rect(0, 0, 200, 200))
	rnd := rand.New(rand.NewPCG(1, 2))
	for i := range img.Pix {
		img.Pix[i] = byte(rnd.Uint32())
	}
	if err := png.Encode(&image, img); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&archive)
	f, err := z.Create("a.bin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write(img.Pix); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	var lock strings.Builder
	lock.WriteString("lockfileVersion: '9.0'\n")
	for i := range 2000 {
		sum := sha512.Sum512([]byte{byte(i), byte(i >> 8)})
		fmt.Fprintf(&lock, "  pkg-%d@1.0.0:\n    resolution: {integrity: sha512-%s}\n", i, base64.StdEncoding.EncodeToString(sum[:]))
	}
	out, pushed := guardedWork(t, true, func(wt string, git func(...string)) {
		put(t, filepath.Join(wt, "a.png"), image.String())
		put(t, filepath.Join(wt, "a.zip"), archive.String())
		put(t, filepath.Join(wt, "pnpm-lock.yaml"), lock.String())
		git("add", "-A")
		git("commit", "-qm", "work")
	})
	if out.GuardBlock != "" || len(out.GuardWarnings) > 0 || pushed == "" {
		t.Errorf("block %q, warnings %v, pushed %v", out.GuardBlock, out.GuardWarnings, pushed != "")
	}
}
