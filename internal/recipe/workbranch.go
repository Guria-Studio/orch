package recipe

import (
	"fmt"
	"os/exec"
	"strings"
)

// The local work branch of Economic and Own: finished tasks land on it, and
// it is never checked out, so the person's folder stays theirs.

func gitCommand(root string, args ...string) *exec.Cmd {
	return exec.Command("git", append([]string{"-C", root}, args...)...) // #nosec G204 -- fixed git subcommands; a branch name is checked by branchProblem first
}

// branchProblem says why name cannot be a branch.
func branchProblem(name string) error {
	if strings.HasPrefix(name, "-") || exec.Command("git", "check-ref-format", "refs/heads/"+name).Run() != nil { // #nosec G204 -- fixed git arguments
		return fmt.Errorf("%q is not a branch name git takes", name)
	}
	return nil
}

// currentBranch is the branch HEAD names, "" when detached or in no repository.
func currentBranch(root string) string {
	out, err := gitCommand(root, "symbolic-ref", "--short", "-q", "HEAD").Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

// makeWorkBranch creates name where HEAD is, or says why it did not.
func makeWorkBranch(rep *Report, root, name string) error {
	has := func(ref string) bool {
		return gitCommand(root, "rev-parse", "--verify", "--quiet", ref+"^{commit}").Run() == nil
	}
	// The line that makes it is worktree.BaseProblem's, which init prints
	// under "First:" and a run and doctor repeat: one line, said once here.
	switch {
	case gitCommand(root, "rev-parse", "--is-inside-work-tree").Run() != nil:
		rep.Notes = append(rep.Notes, fmt.Sprintf("This is no git repository, so no branch %s was made: the line under \"First:\" makes it.", name))
	case has("refs/heads/" + name):
		rep.left("branch "+name, "already there: finished tasks land on it as it is")
	case !has("HEAD"):
		rep.Notes = append(rep.Notes, fmt.Sprintf("There is no commit yet, so no branch %s was made: the line under \"First:\" makes it.", name))
	default:
		if out, err := gitCommand(root, "branch", name).CombinedOutput(); err != nil {
			return fmt.Errorf("git branch %s: %s", name, strings.TrimSpace(string(out)))
		}
		rep.set("branch "+name, "created where you are, not checked out; finished tasks land on it")
	}
	return nil
}
