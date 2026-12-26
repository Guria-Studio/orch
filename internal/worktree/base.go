package worktree

import (
	"fmt"
	"os/exec"
	"strings"
)

// BaseProblem says why task worktrees cannot branch from base in root — not a
// repository, no commit yet, or no such branch — with the one line that fixes
// it; "" when they can. #376: a fresh repository blocked its first task on
// git's "invalid reference: main". The line has to be enough run once: it
// ends by making base when the commit goes to another branch (F31).
func BaseProblem(root, base string) string {
	if base == "" {
		base = "main"
	}
	const commit = `git add -A && git commit -m "orch init"`
	git := func(args ...string) (string, error) {
		out, err := exec.Command("git", append([]string{"-C", root}, args...)...).Output() // #nosec G204 -- fixed git subcommands; base comes from the project's config, which refuses one read as an option
		return strings.TrimSpace(string(out)), err
	}
	has := func(ref string) bool {
		_, err := git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return err == nil
	}
	// thenBranch makes base after the commit, when the commit does not.
	thenBranch := func(current string) string {
		if current == base {
			return ""
		}
		return " && git branch " + base
	}
	if _, err := git("rev-parse", "--is-inside-work-tree"); err != nil {
		// What `git init` will call its branch; git older than 2.35 says
		// nothing, and master was its name then.
		initial, err := git("var", "GIT_DEFAULT_BRANCH")
		if err != nil {
			initial = "master"
		}
		return "each task works on its own git branch, and this is not a git repository yet: git init && " +
			commit + thenBranch(initial)
	}
	if has(base) || has("origin/"+base) {
		return ""
	}
	if !has("HEAD") {
		current, _ := git("symbolic-ref", "--short", "-q", "HEAD")
		return fmt.Sprintf("each task branches from %s, which has no commit yet: %s%s", base, commit, thenBranch(current))
	}
	return fmt.Sprintf("each task branches from %s, which does not exist yet: git branch %s", base, base)
}

// HasRemote says whether root's repository has any remote to push to.
func HasRemote(root string) bool {
	out, err := exec.Command("git", "-C", root, "remote").Output() // #nosec G204 -- fixed git arguments; root is the project root
	return err == nil && strings.TrimSpace(string(out)) != ""
}
