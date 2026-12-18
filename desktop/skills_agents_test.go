package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/skills"
)

func agentState(t *testing.T, got []AgentSkills, target string) AgentSkills {
	t.Helper()
	for _, a := range got {
		if a.Target == target {
			return a
		}
	}
	t.Fatalf("no %s in %+v", target, got)
	return AgentSkills{}
}

// Settings > Command line asks, per agent orch installs skills for (claude
// and codex: the two with a skills folder in the home), whether every skill
// this orch ships is there as shipped. Looking writes nothing.
func TestOrchSkillsState(t *testing.T) {
	s, home := fakeSkills(t)
	embedded, err := skills.List()
	if err != nil || len(embedded) < 2 {
		t.Fatalf("embedded skills = %d, %v", len(embedded), err)
	}

	got := s.OrchSkills()
	if len(got) != 2 {
		t.Fatalf("OrchSkills = %+v, want claude and codex", got)
	}
	for _, target := range []string{"claude", "codex"} {
		if a := agentState(t, got, target); a.State != "missing" || a.Current != 0 || a.Total != len(embedded) {
			t.Errorf("%s = %+v, want missing 0/%d", target, a, len(embedded))
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); !os.IsNotExist(err) {
		t.Errorf("looking created %s/.claude (%v)", home, err)
	}

	// Every skill current in claude is installed; one edited copy is
	// different, which `orch install-skills` keeps without --force.
	for _, sk := range embedded {
		put(t, filepath.Join(home, ".claude/skills", sk.Name, "SKILL.md"), sk.Content, 0o644)
	}
	if a := agentState(t, s.OrchSkills(), "claude"); a.State != "installed" || a.Current != len(embedded) {
		t.Errorf("claude = %+v, want installed", a)
	}
	put(t, filepath.Join(home, ".claude/skills", embedded[0].Name, "SKILL.md"), "edited\n", 0o644)
	if a := agentState(t, s.OrchSkills(), "claude"); a.State != "different" || a.Different != 1 {
		t.Errorf("claude = %+v, want different (1 edited)", a)
	}
}

// Install puts the missing skills in the agents named, keeps an edited copy
// (no force: what `orch install-skills` does), refuses an agent with no
// skills folder and answers the states looked at again.
func TestInstallOrchSkills(t *testing.T) {
	s, home := fakeSkills(t)
	embedded, _ := skills.List()
	edited := filepath.Join(home, ".codex/skills", embedded[0].Name, "SKILL.md")
	put(t, edited, "mine\n", 0o644)

	got, err := s.InstallOrchSkills([]string{"claude", "codex"})
	if err != nil {
		t.Fatal(err)
	}
	if a := agentState(t, got, "claude"); a.State != "installed" {
		t.Errorf("claude after install = %+v", a)
	}
	if a := agentState(t, got, "codex"); a.State != "different" || a.Current != len(embedded)-1 {
		t.Errorf("codex after install = %+v, want the rest installed and the edited one kept", a)
	}
	if b, _ := os.ReadFile(edited); string(b) != "mine\n" {
		t.Errorf("the edited copy was overwritten: %q", b)
	}

	for _, bad := range [][]string{{"opencode"}, {"cursor"}, {""}, {"../x"}} {
		if _, err := s.InstallOrchSkills(bad); err == nil {
			t.Errorf("InstallOrchSkills(%q) accepted", bad)
		}
	}
}
