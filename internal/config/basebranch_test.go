package config

import (
	"path/filepath"
	"strings"
	"testing"
)

// dispatch.base_branch reaches git as an argument (`git fetch origin <base>`):
// a value git would read as an option, or as a refspec that moves another
// branch, is refused at load.
func TestBaseBranchNotAnOption(t *testing.T) {
	cases := []struct {
		name, yaml string
		refused    bool
	}{
		{"a branch", "dispatch: {base_branch: release/1-x}\n", false},
		{"empty", "dispatch: {base_branch: ''}\n", false},
		{"a long option", "dispatch: {base_branch: '--upload-pack=touch x;git-upload-pack'}\n", true},
		{"a short option", "dispatch: {base_branch: '-f'}\n", true},
		{"a refspec", "dispatch: {base_branch: '+main:refs/heads/other'}\n", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			write(t, path, c.yaml)
			_, err := Load(path, filepath.Dir(path))
			if !c.refused {
				if err != nil {
					t.Fatalf("Load: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), "dispatch.base_branch") {
				t.Fatalf("Load error = %v, want one naming dispatch.base_branch", err)
			}
		})
	}
}
