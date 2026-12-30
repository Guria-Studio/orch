package verify

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Under the sandbox the E2E report and its attachments are read only inside
// the worktree: a link out of it neither passes for this run's report nor
// brings a file of the person's into the evidence.
func TestSandboxedE2EReportIsReadInsideTheWorktree(t *testing.T) {
	wt, out := t.TempDir(), t.TempDir()
	own := filepath.Join(out, "private.txt")
	planted := filepath.Join(out, "r.json")
	report := func(attachment string) string {
		return `{"suites":[{"title":"s","specs":[{"title":"t","tests":[{"status":"expected","results":[{"attachments":[{"name":"a","contentType":"text/plain","path":"` + attachment + `"}]}]}]}]}]}`
	}
	put := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(to, path string) {
		t.Helper()
		if err := os.Symlink(to, path); err != nil {
			t.Fatal(err)
		}
	}
	put(own, "private")
	put(planted, report(""))
	link(planted, filepath.Join(wt, "linked.json"))
	link(out, filepath.Join(wt, "dir"))
	link(own, filepath.Join(wt, "file.txt"))
	for _, path := range []string{"linked.json", "dir/r.json"} {
		if _, err := collectE2E(filepath.Join(wt, path), wt, t.TempDir(), "T1", "", true); err == nil {
			t.Errorf("%s: a report from outside the worktree was taken", path)
		}
	}
	for name, src := range map[string]string{
		"outside": own, "link": filepath.Join(wt, "file.txt"), "linked folder": filepath.Join(wt, "dir", "private.txt"),
	} {
		put(filepath.Join(wt, "r.json"), report(src))
		rep, err := collectE2E(filepath.Join(wt, "r.json"), wt, t.TempDir(), "T1", "", true)
		if err != nil || rep.Tests[0].Attachments[0].Path != "" {
			t.Errorf("%s: %v, copied %+v", name, err, rep)
		}
	}
	put(filepath.Join(wt, "shot.txt"), "shot")
	put(filepath.Join(wt, "r.json"), report(filepath.Join(wt, "shot.txt")))
	rep, err := collectE2E(filepath.Join(wt, "r.json"), wt, t.TempDir(), "T1", "", true)
	if err != nil || rep.Tests[0].Attachments[0].Path == "" {
		t.Errorf("an attachment of the worktree was left: %v %+v", err, rep)
	}
	// Off, as before.
	put(filepath.Join(wt, "r.json"), report(own))
	rep, err = collectE2E(filepath.Join(wt, "r.json"), wt, t.TempDir(), "T1", "", false)
	if err != nil || rep.Tests[0].Attachments[0].Path == "" {
		t.Errorf("sandbox off: %v %+v", err, rep)
	}
}

// An attachment that is a pipe is skipped, sandbox or not, without waiting.
func TestE2EAttachmentPipeDoesNotBlock(t *testing.T) {
	wt := t.TempDir()
	pipe := filepath.Join(wt, "pipe")
	if err := syscall.Mkfifo(pipe, 0o600); err != nil {
		t.Skip(err)
	}
	for _, sandboxed := range []bool{false, true} {
		done := make(chan E2EAttachment, 1)
		go func() { done <- copyAttachment("a", "text/plain", pipe, wt, t.TempDir(), "d", sandboxed) }()
		select {
		case a := <-done:
			if a.Path != "" {
				t.Errorf("sandboxed %v: copied %+v", sandboxed, a)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("sandboxed %v: the open waits on the pipe", sandboxed)
		}
	}
}
