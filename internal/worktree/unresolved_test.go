package worktree

import "testing"

func TestConflictMarkedNeedsBothEnds(t *testing.T) {
	for content, want := range map[string]bool{
		"<<<<<<< HEAD\na\n=======\nb\n>>>>>>> main\n": true,
		"Title\n=======\n":                      false,
		"see <<<<<<< and >>>>>>> in the docs\n": false,
		"<<<<<<< only\n":                        false,
	} {
		if got := conflictMarked(content); got != want {
			t.Errorf("conflictMarked(%q) = %v", content, got)
		}
	}
}
