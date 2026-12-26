package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
)

// personalEnv is a temporary HOME and one orch project this Mac has added.
func personalEnv(t *testing.T, cfg string) (*Personal, string, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	if v, ok := os.LookupEnv("ORCH_TASK_ID"); ok {
		t.Setenv("ORCH_TASK_ID", v) // restored after the test
		if err := os.Unsetenv("ORCH_TASK_ID"); err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(t.TempDir(), "app")
	write(t, filepath.Join(root, "tasks.json"), `{"project":"app","tasks":[]}`, 0o600)
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	write(t, paths.ConfigYAML, cfg, 0o600)
	p := newProjects(Settings{Projects: []string{root}})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	return &Personal{projects: p}, root, paths.ConfigYAML
}

func write(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

const ocrConfig = "verify:\n  enabled: true\n  reviewer: ocr\n  ocr_provider: openrouter\n  review_model: acme/one\n"

func stored(t *testing.T) approvals.File {
	t.Helper()
	path, err := approvals.Path()
	if err != nil {
		t.Fatal(err)
	}
	f, err := approvals.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func read(t *testing.T, s *Personal, root string) PersonalState {
	t.Helper()
	st, err := s.Read(context.Background(), root)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func hooksFile(t *testing.T, body string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), ".orch", "hooks.yaml")
	write(t, path, body, mode)
	return path
}

func oneHook(command ...string) string {
	b, _ := json.Marshal(command)
	return "hooks:\n  - events: [run_ended]\n    command: " + string(b) + "\n"
}

func TestReadingApprovesAndWritesNothing(t *testing.T) {
	s, root, _ := personalEnv(t, ocrConfig)
	hooksFile(t, oneHook("/bin/echo", "hi"), 0o600)
	st := read(t, s, root)
	if st.OCR == nil || st.OCR.Approved || st.OCR.Model != "acme/one" || st.OCR.Provider != "openrouter" || len(st.Hooks) != 1 || st.Hooks[0].Approved {
		t.Fatalf("state = %+v, ocr %+v", st, st.OCR)
	}
	if path, _ := approvals.Path(); fileThere(path) {
		t.Fatal("reading wrote the approvals file")
	}
}

func fileThere(path string) bool { _, err := os.Lstat(path); return err == nil }

func TestApproveOCRAcceptsOnlyWhatWasShown(t *testing.T) {
	for _, tc := range []struct{ name, cfg string }{
		{"another model", strings.Replace(ocrConfig, "acme/one", "acme/two", 1)},
		{"another provider", strings.Replace(ocrConfig, "openrouter", "other", 1)},
		{"another reviewer", strings.Replace(ocrConfig, "reviewer: ocr", "reviewer: claude", 1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, root, cfg := personalEnv(t, ocrConfig)
			shown := *read(t, s, root).OCR
			write(t, cfg, tc.cfg, 0o600)
			got, err := s.ApproveOCR(context.Background(), root, shown)
			if err != nil || !got.Changed {
				t.Fatalf("changed = %v, err = %v", got.Changed, err)
			}
			if n := len(stored(t).OCR); n != 0 {
				t.Fatalf("%d approvals written", n)
			}
			if o := got.State.OCR; o != nil && o.Model == shown.Model && o.Provider == shown.Provider {
				t.Fatalf("the new state is not shown: %+v", o)
			}
		})
	}
	t.Run("what is on screen", func(t *testing.T) {
		s, root, _ := personalEnv(t, ocrConfig)
		for _, forged := range []PersonalOCR{{}, {Folder: "/elsewhere", Provider: "openrouter", Model: "acme/one"}} {
			if got, err := s.ApproveOCR(context.Background(), root, forged); err != nil || !got.Changed || len(stored(t).OCR) != 0 {
				t.Fatalf("%+v: changed %v, err %v", forged, got.Changed, err)
			}
		}
		got, err := s.ApproveOCR(context.Background(), root, *read(t, s, root).OCR)
		if err != nil || got.Changed || !got.State.OCR.Approved {
			t.Fatalf("got %+v, %v", got, err)
		}
		key, _ := approvals.ProjectKey(root)
		if !stored(t).OCRApproved(key, "", "openrouter", "acme/one") {
			t.Fatalf("stored = %+v", stored(t))
		}
	})
}

func TestApproveHookIsForTheHashShown(t *testing.T) {
	s, root, _ := personalEnv(t, "")
	script := filepath.Join(t.TempDir(), "hook.sh")
	write(t, script, "#!/bin/sh\ntrue\n", 0o700)
	hooksFile(t, oneHook(script), 0o600)
	shown := read(t, s, root).Hooks[0]
	if !slices.Equal(shown.Covers, []string{`"` + script + `"`}) {
		t.Fatalf("covers = %q", shown.Covers)
	}

	write(t, script, "#!/bin/sh\nrm -rf x\n", 0o700) // the content changed while it was read
	got, err := s.ApproveHook(context.Background(), root, shown.Hash)
	if err != nil || !got.Changed || len(stored(t).Hooks) != 0 {
		t.Fatalf("changed %v, err %v, stored %v", got.Changed, err, stored(t).Hooks)
	}
	now := got.State.Hooks[0]
	if now.Hash == shown.Hash {
		t.Fatal("the new hook is not shown")
	}
	got, err = s.ApproveHook(context.Background(), root, now.Hash)
	if err != nil || got.Changed || !got.State.Hooks[0].Approved || !stored(t).HookApproved(now.Hash) || len(stored(t).Hooks) != 1 {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestHookCommandIsShownWholeWithNothingHidden(t *testing.T) {
	s, root, _ := personalEnv(t, "")
	long := strings.Repeat("a", 5000)
	hooksFile(t, oneHook("/bin/echo", long, "x\u202ey", "two\nlines", "", "tail "), 0o600)
	want := []string{`"/bin/echo"`, `"` + long + `"`, `"x\u202ey"`, `"two\nlines"`, `""`, `"tail "`}
	if got := read(t, s, root).Hooks[0].Command; !slices.Equal(got, want) {
		t.Fatalf("command = %.200q", got)
	}
}

func TestAHooksFileOthersCanWriteIsIgnoredWithItsReason(t *testing.T) {
	for _, tc := range []string{"open", "link"} {
		t.Run(tc, func(t *testing.T) {
			s, root, _ := personalEnv(t, "")
			if tc == "open" {
				hooksFile(t, oneHook("/bin/echo"), 0o666)
			} else {
				target := filepath.Join(t.TempDir(), "h.yaml")
				write(t, target, oneHook("/bin/echo"), 0o600)
				path := hooksFile(t, "", 0o600)
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			st := read(t, s, root)
			if len(st.Hooks) != 0 || st.Ignored == "" || strings.HasPrefix(st.Ignored, "the hooks file is ignored") {
				t.Fatalf("hooks %d, ignored %q", len(st.Hooks), st.Ignored)
			}
		})
	}
}

func TestTheProjectsOwnFilesGiveNoHook(t *testing.T) {
	s, root, _ := personalEnv(t, "hooks:\n  - events: [run_ended]\n    command: [/bin/echo]\n")
	write(t, filepath.Join(root, ".orch", "hooks.yaml"), oneHook("/bin/echo"), 0o600)
	if st, err := s.Read(context.Background(), root); err == nil && len(st.Hooks) != 0 {
		t.Fatalf("hooks = %+v", st.Hooks)
	}
}

func TestLastResultIsByTheHooksHash(t *testing.T) {
	s, root, _ := personalEnv(t, "")
	hooksFile(t, oneHook("/bin/echo"), 0o600)
	hash := read(t, s, root).Hooks[0].Hash
	b, _ := json.Marshal(map[string]any{hash: map[string]string{"event": "run_ended", "at": "2026-12-26T10:00:00Z", "result": "exit 2"}})
	write(t, filepath.Join(os.Getenv("HOME"), ".orch", "hooks-status.json"), string(b), 0o600)
	if h := read(t, s, root).Hooks[0]; h.Result != "exit 2" || h.At != "2026-12-26T10:00:00Z" {
		t.Fatalf("last = %q %q", h.Result, h.At)
	}
}

func TestAServerFolderApprovesNothing(t *testing.T) {
	s, _, _ := personalEnv(t, ocrConfig)
	root := "remote://ab12cd34/srv/it's here"
	st := read(t, s, root)
	want := []string{`orch approve ocr --project-root '/srv/it'\''s here'`, `orch approve hooks --project-root '/srv/it'\''s here'`}
	if !st.Server || st.OCR != nil || len(st.Hooks) != 0 || !slices.Equal(st.Commands, want) {
		t.Fatalf("state = %+v", st)
	}
	if _, err := s.ApproveOCR(context.Background(), root, PersonalOCR{}); err == nil {
		t.Fatal("approved OCR for a server folder")
	}
	if _, err := s.ApproveHook(context.Background(), root, "x"); err == nil {
		t.Fatal("approved a hook for a server folder")
	}
	// A command that would not be what it looks like is not offered.
	if st := read(t, s, "remote://ab12cd34/srv/a\nrm -rf b"); len(st.Commands) != 0 {
		t.Fatalf("commands = %q", st.Commands)
	}
}

func TestOnlyAFolderThisMacAddedAndNeverATask(t *testing.T) {
	s, root, _ := personalEnv(t, ocrConfig)
	other := t.TempDir()
	if _, err := s.Read(context.Background(), other); err == nil {
		t.Fatal("read a folder that was not added")
	}
	if _, err := s.ApproveHook(context.Background(), other, "x"); err == nil {
		t.Fatal("approved from a folder that was not added")
	}
	shown := *read(t, s, root).OCR
	t.Setenv("ORCH_TASK_ID", "T1")
	if _, err := s.ApproveOCR(context.Background(), root, shown); err == nil || len(stored(t).OCR) != 0 {
		t.Fatalf("a task's agent approved: %v", err)
	}
}

// fakeTools gives the window a PATH that holds only these scripts, and no
// install folders, so no real ocr or brew is ever found or run.
func fakeTools(t *testing.T, scripts map[string]string) {
	t.Helper()
	dir := t.TempDir()
	for name, body := range scripts {
		write(t, filepath.Join(dir, name), "#!/bin/sh\n"+body+"\n", 0o700)
	}
	t.Setenv("PATH", dir)
	saved := installDirs
	installDirs = nil
	t.Cleanup(func() { installDirs = saved })
}

func TestOCRToolSaysWhatIsInstalled(t *testing.T) {
	s, root, _ := personalEnv(t, ocrConfig)
	ran := filepath.Join(t.TempDir(), "ran")
	brew := "echo brew >> " + ran

	fakeTools(t, nil)
	if got := s.OCRTool(context.Background()); got.Installed || got.Brew || got.Minimum != "1.15.1" {
		t.Fatalf("nothing there: %+v", got)
	}
	fakeTools(t, map[string]string{"brew": brew, "ocr": "echo \"$*\" >> " + ran + "; echo open-code-review 1.10.0 darwin/arm64"})
	// Reading the settings runs neither.
	read(t, s, root)
	if fileThere(ran) {
		t.Fatal("reading ran a command")
	}
	got := s.OCRTool(context.Background())
	if !got.Installed || !got.Brew || !got.TooOld || got.Version != "1.10.0" {
		t.Fatalf("got %+v", got)
	}
	if b, err := os.ReadFile(ran); err != nil || string(b) != "version\n" { // #nosec G304 -- the test's own file
		t.Fatalf("ran %q, %v", b, err)
	}
}

func TestOCRToolSaysAnotherProgram(t *testing.T) {
	s, _, _ := personalEnv(t, ocrConfig)
	fakeTools(t, map[string]string{"ocr": "echo ocr 2.3.4"})
	got := s.OCRTool(context.Background())
	if got.Other != filepath.Join(os.Getenv("PATH"), "ocr") || got.Version != "" {
		t.Fatalf("got %+v", got)
	}
}

// The key and the test go to orch's own OCR settings, and the command shown is
// the one that runs, whatever HOME is called.
func TestOCRToolCommandsUseOrchsOwnSettings(t *testing.T) {
	s, _, _ := personalEnv(t, ocrConfig)
	home := filepath.Join(t.TempDir(), "o'neil $x")
	t.Setenv("HOME", home)
	got := filepath.Join(t.TempDir(), "got")
	fakeTools(t, map[string]string{"ocr": `echo "$OCR_HOME|$*" >> ` + got})
	tool := s.OCRTool(context.Background())
	if err := os.Remove(got); err != nil { // what the check ran
		t.Fatal(err)
	}
	for _, c := range []string{tool.KeyCommand, tool.TestCommand} {
		cmd := exec.Command("/bin/sh", "-c", c) // #nosec G204 -- against the fake ocr
		cmd.Env = []string{"PATH=" + os.Getenv("PATH") + ":/bin", "HOME=" + home}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%s: %v: %s", c, err, out)
		}
	}
	dir := filepath.Join(home, ".orch", "ocr")
	want := dir + "|config provider\n" + dir + "|llm test\n"
	if b, err := os.ReadFile(got); err != nil || string(b) != want { // #nosec G304 -- the test's own file
		t.Fatalf("got %q, %v, want %q", b, err, want)
	}
	if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("%v, %v", info, err)
	}
}
