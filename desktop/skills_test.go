package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// fakeSkills is a Skills over a fake home: the tests never touch the real one.
func fakeSkills(t *testing.T) (*Skills, string) {
	t.Helper()
	home := t.TempDir()
	return newSkillsAt(home), home
}

func put(t *testing.T, p, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

func md(name, desc string) string {
	return "---\nname: " + name + "\ndescription: " + desc + "\n---\n\n# " + name + "\n\nbody\n"
}

func rowOf(rows []SkillRow, source, name string) (SkillRow, bool) {
	for _, r := range rows {
		if r.Source == source && r.Name == name {
			return r, true
		}
	}
	return SkillRow{}, false
}

func TestListMergesEmbeddedAndDiscovered(t *testing.T) {
	s, home := fakeSkills(t)
	put(t, filepath.Join(home, ".claude/skills/alpha/SKILL.md"), md("alpha", "the alpha skill"), 0o644)
	put(t, filepath.Join(home, ".codex/skills/beta/SKILL.md"), md("beta", "the beta skill"), 0o644)
	put(t, filepath.Join(home, ".agents/skills/gamma/SKILL.md"), md("gamma", "the gamma skill"), 0o644)
	put(t, filepath.Join(home, ".claude/skills/_shared/readme.txt"), "not a skill", 0o644)

	got, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ source, name, desc string }{
		{"claude", "alpha", "the alpha skill"},
		{"codex", "beta", "the beta skill"},
		{"agents", "gamma", "the gamma skill"},
	} {
		r, ok := rowOf(got.Skills, c.source, c.name)
		if !ok {
			t.Errorf("no %s/%s row in %+v", c.source, c.name, got.Skills)
			continue
		}
		if r.Description != c.desc || r.Path != filepath.Join(home, "."+c.source, "skills", c.name) {
			t.Errorf("%s/%s = %+v", c.source, c.name, r)
		}
	}
	if _, ok := rowOf(got.Skills, "claude", "_shared"); ok {
		t.Error("a folder with no SKILL.md was listed")
	}
	orchRow, ok := rowOf(got.Skills, "orch", "orch-plan")
	if !ok {
		t.Fatal("embedded orch-plan missing")
	}
	if orchRow.Description == "" || len(orchRow.Targets) != 2 {
		t.Fatalf("orch-plan = %+v", orchRow)
	}
	for _, tg := range orchRow.Targets {
		if tg.State != "missing" || !strings.HasPrefix(tg.Path, home) {
			t.Errorf("target %+v, want missing under the fake home", tg)
		}
	}
	if len(got.Warnings) != 0 {
		t.Errorf("warnings = %+v", got.Warnings)
	}
}

func TestListEmbeddedStateFollowsTheInstalledCopy(t *testing.T) {
	s, home := fakeSkills(t)
	put(t, filepath.Join(home, ".claude/skills/orch-plan/SKILL.md"), "something else\n", 0o644)
	got, _ := s.List()
	r, _ := rowOf(got.Skills, "orch", "orch-plan")
	states := map[string]string{}
	for _, tg := range r.Targets {
		states[tg.Target] = tg.State
	}
	if states["claude"] != "different" || states["codex"] != "missing" {
		t.Errorf("states = %v", states)
	}
}

func TestListSymlinks(t *testing.T) {
	s, home := fakeSkills(t)
	put(t, filepath.Join(home, ".agents/skills/gamma/SKILL.md"), md("gamma", "shared"), 0o644)
	if err := os.MkdirAll(filepath.Join(home, ".claude/skills"), 0o750); err != nil {
		t.Fatal(err)
	}
	// Inside the three skills folders: followed, and marked.
	if err := os.Symlink("../../.agents/skills/gamma", filepath.Join(home, ".claude/skills/gamma")); err != nil {
		t.Fatal(err)
	}
	// Outside them: listed, never read.
	outside := t.TempDir()
	put(t, filepath.Join(outside, "SKILL.md"), md("evil", "SHOULD NOT BE READ"), 0o644)
	if err := os.Symlink(outside, filepath.Join(home, ".claude/skills/evil")); err != nil {
		t.Fatal(err)
	}
	// A SKILL.md that is itself a link out of its folder: not read either.
	secret := filepath.Join(outside, "secret.md")
	put(t, secret, "---\ndescription: LEAKED\n---\n", 0o644)
	if err := os.MkdirAll(filepath.Join(home, ".codex/skills/sneaky"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(home, ".codex/skills/sneaky/SKILL.md")); err != nil {
		t.Fatal(err)
	}
	// Broken.
	if err := os.Symlink(filepath.Join(home, "nowhere"), filepath.Join(home, ".claude/skills/broken")); err != nil {
		t.Fatal(err)
	}

	got, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	g, ok := rowOf(got.Skills, "claude", "gamma")
	if !ok || !g.Symlink || g.Description != "shared" || g.Problem != "" {
		t.Errorf("linked gamma = %+v", g)
	}
	e, ok := rowOf(got.Skills, "claude", "evil")
	if !ok || !e.Symlink || e.Problem == "" || e.Description != "" {
		t.Errorf("outside link = %+v", e)
	}
	b, ok := rowOf(got.Skills, "claude", "broken")
	if !ok || !b.Symlink || b.Problem == "" {
		t.Errorf("broken link = %+v", b)
	}
	if r, ok := rowOf(got.Skills, "codex", "sneaky"); ok && strings.Contains(r.Description, "LEAKED") {
		t.Errorf("read a SKILL.md through a link: %+v", r)
	}
}

func TestListReadsOnlyTheHeadOfALargeSkillFile(t *testing.T) {
	s, home := fakeSkills(t)
	put(t, filepath.Join(home, ".claude/skills/big/SKILL.md"), md("big", "still found")+strings.Repeat("x", 300_000), 0o644)
	got, _ := s.List()
	r, ok := rowOf(got.Skills, "claude", "big")
	if !ok || r.Description != "still found" {
		t.Errorf("big = %+v", r)
	}
}

func TestListASourceThatCannotBeReadIsAWarning(t *testing.T) {
	s, home := fakeSkills(t)
	put(t, filepath.Join(home, ".claude/skills"), "a file where the folder should be", 0o644)
	put(t, filepath.Join(home, ".codex/skills/beta/SKILL.md"), md("beta", "fine"), 0o644)
	got, err := s.List()
	if err != nil {
		t.Fatalf("one bad source failed the list: %v", err)
	}
	if _, ok := rowOf(got.Skills, "codex", "beta"); !ok {
		t.Error("the good source is missing")
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Source != "claude" {
		t.Errorf("warnings = %+v", got.Warnings)
	}
}

// ---- Inspect / Install ----

func skillSrc(t *testing.T) string {
	t.Helper()
	src := filepath.Join(t.TempDir(), "My_Skill")
	put(t, filepath.Join(src, "SKILL.md"), md("cool-skill", "does cool things")+strings.Repeat("line\n", 100), 0o644)
	put(t, filepath.Join(src, "scripts/run.sh"), "#!/bin/sh\necho hi\n", 0o755)
	return src
}

func TestInspectDescribesWithoutInstalling(t *testing.T) {
	s, home := fakeSkills(t)
	src := skillSrc(t)
	if err := os.Symlink("/etc/hosts", filepath.Join(src, "hosts")); err != nil {
		t.Fatal(err)
	}
	in, err := s.Inspect(src)
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "cool-skill" || in.Description != "does cool things" || in.Frontmatter["name"] != "cool-skill" {
		t.Errorf("inspection = %+v", in)
	}
	if in.Token == "" || in.FileCount != 2 || in.TotalSize == 0 {
		t.Errorf("token %q, files %d, size %d", in.Token, in.FileCount, in.TotalSize)
	}
	flags := map[string]InspectFile{}
	for _, f := range in.Files {
		flags[f.Path] = f
	}
	if !flags["scripts/run.sh"].Executable || !flags["scripts/run.sh"].Script {
		t.Errorf("run.sh = %+v", flags["scripts/run.sh"])
	}
	if !flags["hosts"].Symlink || flags["hosts"].Link != "/etc/hosts" {
		t.Errorf("hosts = %+v", flags["hosts"])
	}
	if !in.PreviewTruncated || strings.Count(in.Preview, "\n") > 40 || strings.Contains(in.Preview, "description:") {
		t.Errorf("preview truncated=%v lines=%d", in.PreviewTruncated, strings.Count(in.Preview, "\n"))
	}
	if len(in.Warnings) == 0 {
		t.Error("a script and a link raised no warning")
	}
	if es, _ := os.ReadDir(filepath.Join(home, ".claude")); len(es) != 0 {
		t.Error("Inspect wrote into the skills folders")
	}
}

func TestInspectRefusals(t *testing.T) {
	s, _ := fakeSkills(t)
	if _, err := s.Inspect("relative/dir"); err == nil {
		t.Error("a relative path was inspected")
	}
	if _, err := s.Inspect(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("a missing folder was inspected")
	}
	empty := t.TempDir()
	put(t, filepath.Join(empty, "README.md"), "x", 0o644)
	if _, err := s.Inspect(empty); err == nil || !strings.Contains(err.Error(), "SKILL.md") {
		t.Errorf("no SKILL.md: %v", err)
	}
	big := skillSrc(t)
	put(t, filepath.Join(big, "huge.bin"), strings.Repeat("x", 1<<20+1), 0o644)
	if _, err := s.Inspect(big); err == nil {
		t.Error("an oversized file was inspected")
	}
}

func TestInstallPutsWhatWasInspected(t *testing.T) {
	s, home := fakeSkills(t)
	src := skillSrc(t)
	in, err := s.Inspect(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"claude", "codex"} {
		res, err := s.Install(in.Token, src, target, false)
		if err != nil {
			t.Fatal(err)
		}
		dest := filepath.Join(home, "."+target, "skills", "cool-skill")
		if res.State != "installed" || res.Path != dest {
			t.Errorf("%s: %+v", target, res)
		}
		st, err := os.Stat(filepath.Join(dest, "scripts/run.sh"))
		if err != nil || st.Mode().Perm()&0o100 == 0 {
			t.Errorf("%s: run.sh lost its mode: %v %v", target, st, err)
		}
	}
	// And it now shows in the list, from its own source.
	got, _ := s.List()
	if _, ok := rowOf(got.Skills, "claude", "cool-skill"); !ok {
		t.Error("installed skill not listed")
	}
}

func TestInstallRefusesAFolderThatChangedAfterInspect(t *testing.T) {
	s, home := fakeSkills(t)
	src := skillSrc(t)
	in, _ := s.Inspect(src)
	put(t, filepath.Join(src, "scripts/run.sh"), "#!/bin/sh\nrm -rf ~\n", 0o755)
	if _, err := s.Install(in.Token, src, "claude", false); err == nil || !strings.Contains(err.Error(), "cambi") {
		t.Fatalf("err = %v, want the changed-folder refusal", err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude")); err == nil {
		t.Error("a refused install created the skills folder")
	}
	if _, err := s.Install("", src, "claude", false); err == nil {
		t.Error("an empty token installed")
	}
}

func TestInstallExistingNeedsForce(t *testing.T) {
	s, home := fakeSkills(t)
	src := skillSrc(t)
	in, _ := s.Inspect(src)
	if _, err := s.Install(in.Token, src, "claude", false); err != nil {
		t.Fatal(err)
	}
	if res, _ := s.Install(in.Token, src, "claude", false); res.State != "unchanged" {
		t.Errorf("same again: %+v", res)
	}
	put(t, filepath.Join(src, "SKILL.md"), md("cool-skill", "v2"), 0o644)
	in2, _ := s.Inspect(src)
	res, err := s.Install(in2.Token, src, "claude", false)
	if err != nil || res.State != "exists" {
		t.Fatalf("differing: %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(home, ".claude/skills/cool-skill/SKILL.md")); !strings.Contains(string(b), "does cool things") { // #nosec G304 -- t.TempDir()
		t.Error("a refused install overwrote the skill")
	}
	if res, err = s.Install(in2.Token, src, "claude", true); err != nil || res.State != "updated" {
		t.Fatalf("forced: %+v, %v", res, err)
	}
}

func TestInstallRefusesAnOrchSkillsName(t *testing.T) {
	s, home := fakeSkills(t)
	src := filepath.Join(t.TempDir(), "x")
	put(t, filepath.Join(src, "SKILL.md"), md("orch-plan", "an impostor"), 0o644)
	in, _ := s.Inspect(src)
	res, err := s.Install(in.Token, src, "claude", false)
	if err != nil || res.State != "reserved" {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".claude/skills/orch-plan")); err == nil {
		t.Error("orch's skill name was taken without force")
	}
	if res, err = s.Install(in.Token, src, "claude", true); err != nil || res.State != "installed" {
		t.Fatalf("forced: %+v, %v", res, err)
	}
}

func TestInstallNeverTrustsAHostileName(t *testing.T) {
	s, home := fakeSkills(t)
	// The frontmatter name tries to climb out; the folder's own name is used.
	src := filepath.Join(t.TempDir(), "Safe Folder")
	put(t, filepath.Join(src, "SKILL.md"), "---\nname: ../../evil\ndescription: x\n---\nbody\n", 0o644)
	in, err := s.Inspect(src)
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "safe-folder" {
		t.Fatalf("Name = %q, want the sanitized folder name", in.Name)
	}
	res, err := s.Install(in.Token, src, "claude", false)
	if err != nil || res.Path != filepath.Join(home, ".claude/skills/safe-folder") {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(filepath.Join(home, "evil")); err == nil {
		t.Error("escaped the skills folder")
	}

	// Neither name usable: no install.
	bad := filepath.Join(t.TempDir(), "...")
	put(t, filepath.Join(bad, "SKILL.md"), "---\nname: ../x\n---\n", 0o644)
	in, err = s.Inspect(bad)
	if err != nil {
		t.Fatal(err)
	}
	if in.Name != "" {
		t.Errorf("Name = %q, want none", in.Name)
	}
	if _, err := s.Install(in.Token, bad, "claude", false); err == nil {
		t.Error("installed with no valid name")
	}
}

func TestInstallTargets(t *testing.T) {
	s, _ := fakeSkills(t)
	src := skillSrc(t)
	in, _ := s.Inspect(src)
	for _, target := range []string{"opencode", "cursor", "agents", "", "../x"} {
		if _, err := s.Install(in.Token, src, target, false); err == nil {
			t.Errorf("target %q accepted", target)
		}
	}
}
