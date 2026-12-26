package project

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/atomize"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
)

func TestHasAnchor(t *testing.T) {
	spec := "# F11 — Data\n\n## F11.1 — Package: loading\n\n### F11.1.T1 — Load the dataset\n\n### F11.1.T10: Clean it\n\n" +
		"```markdown\n### F11.1.T7 — An example, not a section\n```\n\n" +
		"## Acceptance criteria\n\n<a id=\"custom-anchor\"></a>\n## Notes {#notes-id}\r\n"
	tests := []struct {
		anchor string
		want   bool
	}{
		{"F11.1.T1", true},
		{"F11.1.T10", true},
		{"F11.1.T2", false},
		{"F11.1", true},               // the package heading
		{"F11.1.T7", false},           // only inside a fence
		{"acceptance-criteria", true}, // a GitHub slug
		{"Acceptance-Criteria", true}, // slugs are matched case-insensitively
		{"custom-anchor", true},       // <a id="...">
		{"notes-id", true},            // {#...}
		{"F11", true},                 // the phase heading
		{"F1", false},                 // a prefix of F11 is not F11's anchor
		{"", true},
	}
	for _, tt := range tests {
		if got := HasAnchor(spec, tt.anchor); got != tt.want {
			t.Errorf("HasAnchor(%q) = %v, want %v", tt.anchor, got, tt.want)
		}
	}
}

// TestSpecSection: a small task's agent is told that the section is whole and
// not to open the file (F28), and the reviewer judges against it, so a line
// that only looks like a heading must not cut it.
func TestSpecSection(t *testing.T) {
	const (
		head = "# F1 — P\n\n## F1.1 — K\n\n"
		one  = "### F1.1.T1 — One\n\nBefore.\n\n"
		sign = "\nThen `func Load(n int) error`.\n\n"
		two  = "### F1.1.T2 — Two\n\nOther.\n"

		field = "- **Model**: pi/small\n"
	)
	crlf := func(s string) string { return strings.ReplaceAll(s, "\n", "\r\n") }
	tests := []struct {
		name, anchor           string
		before, section, after string
	}{
		{"up to the next task", "F1.1.T1", head, one + sign, two},
		{"up to the end of the file", "F1.1.T2", head + one, two, ""},
		{"up to the next package", "F1.1.T1", head, one + sign, "## F1.2 — K\n\nx\n"},
		{"no such task", "F1.1.T3", head + one + two, "", ""},
		{"no anchor", "", "", head + one + two, ""},

		// Code is not a heading.
		{"a backtick fence", "F1.1.T1", head, one + "```sh\n# install\n```\n" + sign, two},
		{"a tilde fence", "F1.1.T1", head, one + "~~~sh\n# install\n~~~\n" + sign, two},
		{"a longer fence around another", "F1.1.T1", head, one + "````md\n```\n# install\n```\n# more\n````\n" + sign, two},
		{"a task in a fence", "F1.1.T1", head, one + "```md\n### F1.1.T9 — An example\n```\n" + sign, two},
		{"a fence around the other kind", "F1.1.T1", head, one + "~~~md\n```sh\n# install\n~~~\n" + sign, two},
		{"a fence line with text does not close", "F1.1.T1", head, one + "```md\n```sh\n# install\n```\n" + sign, two},
		{"a longer line closes", "F1.1.T1", head, one + "```sh\n# install\n`````\n" + sign, two},
		{"a fence in a list", "F1.1.T1", head, one + "1. Run:\n\n     ```sh\n# install\n     ```\n" + sign, two},
		{"code in a line is not a fence", "F1.1.T1", head, one + "```make test``` runs it.\n" + sign, two},
		{"code indented with a tab", "F1.1.T1", head, one + "\t# install\n" + sign, two},
		{"code indented with four spaces", "F1.1.T1", head, one + "    # install\n" + sign, two},
		{"CRLF", "F1.1.T1", crlf(head), crlf(one + "~~~sh\n# install\n~~~\n" + sign), crlf(two)},

		// A task ends where `orch atomize` ends it, or at a higher heading.
		{"a lower heading", "F1.1.T1", head, one + "#### Contract\n" + sign, two},
		{"a heading of its level without an id", "F1.1.T1", head, one + "### Contract\n" + sign, two},
		{"one that only looks like an id", "F1.1.T1", head, one + "### F1 score\n" + sign, two},
		{"a task without a title", "F1.1.T1", head, one + sign, "### F1.1.T3\n\nx\n"},
		{"a task with its hashes glued", "F1.1.T1", head, one + sign, "###F1.1.T3 — Three\n\nx\n"},
		// A higher heading that is no header ends it only after its fields:
		// until then `orch atomize` reads what follows as the task.
		{"a higher heading after the fields", "F1.1.T1", head, one + sign + field, "## Notes\n\nx\n"},
		{"an indented heading after the fields", "F1.1.T1", head, one + sign + field, "   ## Notes\n\nx\n"},
		{"a higher heading before the fields", "F1.1.T1", head, one + "## Contract\n\n```go\nfunc A()\n```\n\n" + field, "## Manual check\n\nx\n"},
		{"two of them before the fields", "F1.1.T1", head, one + "## Contract\n" + sign + "# Appendix\n" + sign + field, "## Notes\n\nx\n"},
		{"and no fields", "F1.1.T1", head, one + "## Notes\n" + sign, two},
		{"and no fields, in the last task", "F1.1.T2", head + one, two + "\n## Contract\n" + sign, ""},
		{"and fields, in the last task", "F1.1.T2", head + one, two + "\n## Contract\n" + sign + field, "## Notes\n\nx\n"},
		{"a label that is no field", "F1.1.T1", head, one + "- **Owner**: me\n\n## Contract\n" + sign, two},
		{"a field in a backtick fence", "F1.1.T1", head, one + "```md\n" + field + "```\n## Contract\n" + sign, two},
		{"a field in a tilde fence", "F1.1.T1", head, one + "~~~md\n" + field + "~~~\n## Contract\n" + sign, two},
		{"a field in a comment", "F1.1.T1", head, one + "<!--\n" + field + "-->\n## Contract\n" + sign, two},
		// atomize reports no header it cannot read there, nor ends the task.
		{"a bad header in a comment", "F1.1.T1", head, one + "<!--\n## F1.2 to do\n-->\n" + sign, two},
		{"a bad header in a tilde fence", "F1.1.T1", head, one + "~~~md\n## F1.2 to do\n~~~\n" + sign, two},

		// Any other anchor ends at the next heading of its level or higher.
		{"a slug", "the-contract", head, "### The contract\n" + sign, "### Notes\n\nx\n"},
		{"an explicit id", "c", head, "### Contract {#c}\n" + sign, "### Notes\n\nx\n"},
		{"a task's id on another heading", "F9.1.T1", head, "### Contract {#F9.1.T1}\n" + sign, "### Notes\n\nx\n"},
		{"a package", "F1.2", head, "## F1.2 — K\n" + sign, "## Notes\n\nx\n"},
		// It keeps the reading it always had, where every ``` line goes in or out
		// of code, ~~~ is no fence, and a tab before a # is an indent.
		{"a package with a fence in a fence", "F1.2", head, "## F1.2 — K\n\n```markdown\n```sh\nmake\n```\n## Config\n```\n" + sign, "## Notes\n\nx\n"},
		{"a package with a tilde fence", "F1.2", head, "## F1.2 — K\n\n~~~sh\n", "# install\n~~~\n" + sign},
		{"a slug with code after a tab", "the-contract", head, "### The contract\n\n", "\t# install\n" + sign},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "f1.md"), []byte(tt.before+tt.section+tt.after), 0o600); err != nil {
				t.Fatal(err)
			}
			want := tt.section
			if tt.after != "" {
				// The line break before the heading that ends it is not kept.
				want = strings.TrimSuffix(want, "\n")
			}
			got, err := SpecSection(dir, "", "f1.md#"+tt.anchor, guard.Checkout{})
			if err != nil {
				t.Fatal(err)
			}
			if got != want {
				t.Errorf("SpecSection(%q) = %q\nwant %q", tt.anchor, got, want)
			}
		})
	}
}

// TestSpecSectionOfEveryTask: atomize goes in or out of code at every ``` line
// and does not know ~~~, so one stray fence makes it and Markdown read the rest
// of the file differently. It still reads the four tasks here, and each has to
// keep its own section.
func TestSpecSectionOfEveryTask(t *testing.T) {
	const (
		one = "### F1.1.T1 — One\n\nWrite the README:\n\n"
		end = "\nThe end of one.\n\n"
	)
	rest := []string{
		"### F1.1.T2 — Two\n\nTwo.\n\n",
		"### F1.1.T3 — Three\n\n```go\nfunc Three()\n```\n\n",
		"### F1.1.T4 — Four\n\nFour.\n",
	}
	tests := []struct{ name, first string }{
		{"a fence in a fence of the same length", one + "```markdown\n# App\n```bash\nnpm i\n```\nDone.\n```\n" + end},
		{"and a heading after the inner one", one + "```markdown\n# App\n```bash\nnpm i\n```\n## Config\n```\n" + end},
		{"a tilde fence that never closes", one + "~~~sh\nnpm i\n" + end},
		{"a tilde fence around a backtick one", one + "~~~md\n```sh\nnpm i\n```\n~~~\n" + end},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "f1.md")
			sections := append([]string{tt.first}, rest...)
			spec := "# F1 — P\n\n## F1.1 — K\n\n" + strings.Join(sections, "")
			if err := os.WriteFile(path, []byte(spec), 0o600); err != nil {
				t.Fatal(err)
			}
			tasks := atomize.ParseText(spec, path, dir, "").Tasks
			if len(tasks) != len(sections) {
				t.Fatalf("atomize read %d tasks, want %d", len(tasks), len(sections))
			}
			for i, task := range tasks {
				want := sections[i]
				if i < len(sections)-1 {
					want = strings.TrimSuffix(want, "\n")
				}
				if got, err := SpecSection(dir, "", task.SpecRef, guard.Checkout{}); err != nil || got != want {
					t.Errorf("SpecSection(%s) = %q, %v\nwant %q", task.SpecRef, got, err, want)
				}
			}
		})
	}
}

// TestSpecSectionOfATaskInATildeFence: atomize and HasAnchor read that task, so
// it has a section.
func TestSpecSectionOfATaskInATildeFence(t *testing.T) {
	const spec = "~~~md\n### F1.1.T1 — An example\n\nText.\n~~~\n"
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "f1.md"), []byte(spec), 0o600); err != nil {
		t.Fatal(err)
	}
	if !HasAnchor(spec, "F1.1.T1") {
		t.Error("HasAnchor = false, want true")
	}
	want := strings.TrimPrefix(spec, "~~~md\n")
	if got, err := SpecSection(dir, "", "f1.md#F1.1.T1", guard.Checkout{}); err != nil || got != want {
		t.Errorf("SpecSection = %q, %v, want %q", got, err, want)
	}
}

func TestCheckSpecRef(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "specs"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "specs", "f1.md"), []byte("### F1.1.T1 — x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		ref  string
		want SpecRefCheck
	}{
		{"f1.md#F1.1.T1", SpecRefCheck{Ref: "f1.md#F1.1.T1", File: "specs/f1.md", Anchor: "F1.1.T1", FileFound: true, AnchorFound: true}},
		// Pre-bug-12 refs carry the spec root themselves.
		{"specs/f1.md#F1.1.T1", SpecRefCheck{Ref: "specs/f1.md#F1.1.T1", File: "specs/f1.md", Anchor: "F1.1.T1", FileFound: true, AnchorFound: true}},
		{"f1.md#F1.1.T2", SpecRefCheck{Ref: "f1.md#F1.1.T2", File: "specs/f1.md", Anchor: "F1.1.T2", FileFound: true}},
		{"f1.md", SpecRefCheck{Ref: "f1.md", File: "specs/f1.md", FileFound: true, AnchorFound: true}},
		{"f11.md#F11.1.T1", SpecRefCheck{Ref: "f11.md#F11.1.T1", File: "specs/f11.md", Anchor: "F11.1.T1"}},
		{"", SpecRefCheck{AnchorFound: true}},
	}
	for _, tt := range tests {
		got, err := CheckSpecRef(root, "specs", tt.ref)
		if err != nil {
			t.Fatalf("CheckSpecRef(%q): %v", tt.ref, err)
		}
		if got != tt.want {
			t.Errorf("CheckSpecRef(%q) = %+v\nwant %+v", tt.ref, got, tt.want)
		}
		if wantOK := tt.ref == "" || (tt.want.FileFound && tt.want.AnchorFound); got.OK() != wantOK {
			t.Errorf("CheckSpecRef(%q).OK() = %v, want %v", tt.ref, got.OK(), wantOK)
		}
	}
}

// TestGitStateOf is the state `orch atomize` warns about (#341): where a spec
// stands against the branch a task's worktree starts from.
func TestGitStateOf(t *testing.T) {
	root := t.TempDir()
	remote := filepath.Join(t.TempDir(), "remote.git")
	gitIn(t, "", "init", "-q", "--bare", remote)
	gitIn(t, root, "init", "-q")
	gitIn(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
	writeFile(t, root, "specs/pushed.md", "a\n")
	writeFile(t, root, "specs/edited.md", "a\n")
	gitIn(t, root, "add", "-A")
	gitIn(t, root, "commit", "-q", "-m", "one")
	gitIn(t, root, "remote", "add", "origin", remote)
	gitIn(t, root, "push", "-q", "origin", "main")
	writeFile(t, root, "specs/committed.md", "a\n")
	gitIn(t, root, "add", "specs/committed.md")
	gitIn(t, root, "commit", "-q", "-m", "two")
	writeFile(t, root, "specs/edited.md", "b\n")
	writeFile(t, root, "specs/new.md", "a\n")

	tests := []struct {
		path string
		want SpecGitState
	}{
		{"specs/pushed.md", SpecGitState{InRepo: true, BaseRef: "origin/main", OnBase: true}},
		{"specs/edited.md", SpecGitState{InRepo: true, Modified: true, BaseRef: "origin/main", OnBase: true}},
		{"specs/committed.md", SpecGitState{InRepo: true, BaseRef: "origin/main"}},
		{"specs/new.md", SpecGitState{InRepo: true, Untracked: true, BaseRef: "origin/main"}},
	}
	for _, tt := range tests {
		if got := GitStateOf(root, tt.path, "main"); got != tt.want {
			t.Errorf("GitStateOf(%s) = %+v\nwant %+v", tt.path, got, tt.want)
		}
	}
	if got := GitStateOf(t.TempDir(), "specs/new.md", "main"); got != (SpecGitState{}) {
		t.Errorf("outside a repo = %+v, want the zero state", got)
	}
}

func writeFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	// #nosec G204 -- this file's own fixed git subcommands.
	cmd := exec.Command("git", append([]string{"-c", "user.email=test@example.test", "-c", "user.name=test"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// The task's prompt is sent to a provider: its section of the spec comes from
// the repository, and from no secret file.
func TestSpecSectionStaysInTheRepository(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "repo")
	put := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link := func(name, target string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	body := "## Load {#load}\nthe text\n"
	put(filepath.Join(dir, ".git", "config"), body)
	put(filepath.Join(dir, "specs", "f1.md"), body)
	put(filepath.Join(dir, "docs", "spec.md"), body)
	put(filepath.Join(dir, ".env"), body)
	put(filepath.Join(root, "outside.md"), body)
	link("specs/in.md", "../docs/spec.md")
	link("specs/out.md", filepath.Join(root, "outside.md"))
	link("specs/env.md", "../.env")
	link("specs/git.md", "../.git/config")
	link("shared", root)

	for _, ref := range []string{"f1.md#load", "specs/f1.md#load", "f1.md", "docs/spec.md#load", "in.md#load", "../docs/spec.md"} {
		got, err := SpecSection(dir, "specs", ref, guard.Checkout{})
		if err != nil || !strings.Contains(got, "the text") {
			t.Errorf("SpecSection(%q) = %q, %v", ref, got, err)
		}
	}
	for _, ref := range []string{"out.md#load", "env.md", "git.md", "../../outside.md", ".env", "shared/outside.md"} {
		got, err := SpecSection(dir, "specs", ref, guard.Checkout{})
		if got != "" || err == nil {
			t.Errorf("SpecSection(%q) = %q, %v, want it refused", ref, got, err)
		}
	}
}

// Titles for reports go to no provider: a specs folder the person keeps
// elsewhere, through a link, is read.
func TestSpecOutlineFollowsALinkOutOfTheRepository(t *testing.T) {
	outside, root := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "f1.md"), []byte("# F1 — Data\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "specs")); err != nil {
		t.Fatal(err)
	}
	got, err := SpecOutline(root, "specs", []model.Task{{ID: "F1.1.T1", SpecRef: "f1.md"}})
	if err != nil || got.Phases[1] != "Data" {
		t.Errorf("SpecOutline = %v, %v", got.Phases, err)
	}
}
