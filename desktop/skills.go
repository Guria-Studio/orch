package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/skills"
)

// Skills is bound to the page: the skills orch ships, the ones found in the
// agents' skills folders, and a local-folder install that is inspected first.
//
// There is no network here on purpose: a skill comes from a folder on this
// machine, and nothing in it is ever run.
type Skills struct {
	claudeDir, codexDir, agentsDir string
}

// newSkills reads the real home (and $CODEX_HOME, as `orch install-skills`
// does for codex).
func newSkills() *Skills {
	home, err := os.UserHomeDir()
	if err != nil {
		return &Skills{}
	}
	s := newSkillsAt(home)
	if h := os.Getenv("CODEX_HOME"); h != "" {
		s.codexDir = filepath.Join(h, "skills")
	}
	return s
}

// newSkillsAt is a Skills over the given home: the tests' door.
func newSkillsAt(home string) *Skills {
	return &Skills{
		claudeDir: filepath.Join(home, ".claude", "skills"),
		codexDir:  filepath.Join(home, ".codex", "skills"),
		agentsDir: filepath.Join(home, ".agents", "skills"),
	}
}

// readCap is how much of a SKILL.md is read to list it: the frontmatter is at
// the top, the rest is not needed.
const readCap = 64 << 10

// TargetState is an embedded skill in one agent's skills folder.
type TargetState struct {
	Target string `json:"target"` // "claude" | "codex"
	State  string `json:"state"`  // "current" | "missing" | "different"
	Path   string `json:"path"`
}

// SkillRow is one skill in the list.
type SkillRow struct {
	Name        string `json:"name"`
	Source      string `json:"source"` // "orch" | "claude" | "codex" | "agents"
	Description string `json:"description"`
	// Path is the folder it was found in; "" for orch's embedded ones.
	Path string `json:"path"`
	// Symlink marks an entry that is a link. One that points into the three
	// skills folders is followed and read; one that points anywhere else (or
	// nowhere) is listed with Problem set and is never read.
	Symlink bool   `json:"symlink"`
	Problem string `json:"problem"`
	// Targets is only for orch's embedded skills.
	Targets []TargetState `json:"targets"`
}

// SourceWarning is a source that could not be listed.
type SourceWarning struct {
	Source  string `json:"source"`
	Message string `json:"message"`
}

// SkillList is what List returns: a source that fails is a warning, never
// the end of the list.
type SkillList struct {
	Skills   []SkillRow      `json:"skills"`
	Warnings []SourceWarning `json:"warnings"`
}

// List is orch's embedded skills (with their install state in claude and
// codex) followed by what is installed in ~/.claude/skills, ~/.codex/skills
// and ~/.agents/skills.
func (s *Skills) List() (SkillList, error) {
	out := SkillList{Skills: []SkillRow{}, Warnings: []SourceWarning{}}
	opts := skills.Options{ClaudeDir: s.claudeDir, CodexDir: s.codexDir}

	embedded, err := skills.List()
	if err != nil {
		out.Warnings = append(out.Warnings, SourceWarning{"orch", err.Error()})
	}
	for _, sk := range embedded {
		row := SkillRow{Name: sk.Name, Source: "orch", Description: short(sk.Description()), Targets: []TargetState{}}
		for _, target := range []skills.Target{skills.TargetClaude, skills.TargetCodex} {
			st, path, err := skills.StateOf(sk, target, opts)
			if err != nil {
				row.Problem = err.Error()
				continue
			}
			row.Targets = append(row.Targets, TargetState{Target: string(target), State: string(st), Path: path})
		}
		out.Skills = append(out.Skills, row)
	}

	sources := []struct{ name, dir string }{{"claude", s.claudeDir}, {"codex", s.codexDir}, {"agents", s.agentsDir}}
	// Where a link may lead and still be read: the three folders themselves.
	var roots []string
	for _, src := range sources {
		if real, err := filepath.EvalSymlinks(src.dir); err == nil {
			roots = append(roots, real)
		}
	}
	for _, src := range sources {
		rows, err := discover(src.name, src.dir, roots)
		if err != nil {
			out.Warnings = append(out.Warnings, SourceWarning{src.name, err.Error()})
		}
		out.Skills = append(out.Skills, rows...)
	}
	return out, nil
}

// discover lists the skills under dir (<dir>/<name>/SKILL.md). A missing dir
// is no skills, not an error.
func discover(source, dir string, roots []string) ([]SkillRow, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var rows []SkillRow
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		row := SkillRow{Name: e.Name(), Source: source, Path: p}
		real := p
		if e.Type()&fs.ModeSymlink != 0 {
			row.Symlink = true
			var err error
			if real, err = filepath.EvalSymlinks(p); err != nil {
				row.Problem = "enlace roto"
				rows = append(rows, row)
				continue
			}
			if !within(real, roots) {
				row.Problem = "enlace fuera de las carpetas de skills: no se lee"
				rows = append(rows, row)
				continue
			}
		}
		if info, err := os.Stat(real); err != nil || !info.IsDir() {
			continue
		}
		head, err := readHead(real)
		if errors.Is(err, fs.ErrNotExist) {
			continue // a folder with no SKILL.md is not a skill (e.g. _shared)
		}
		if err != nil {
			row.Problem = err.Error()
		} else {
			row.Description = short(skills.Frontmatter(head)["description"])
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// readHead reads the first readCap bytes of dir/SKILL.md through an os.Root on
// dir: a SKILL.md that is a link out of its folder is refused, and one that is
// not a regular file is not read.
func readHead(dir string) (string, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	info, err := root.Lstat("SKILL.md")
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", errors.New("SKILL.md no es un archivo normal")
	}
	f, err := root.Open("SKILL.md")
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, readCap))
	return string(b), err
}

func within(p string, roots []string) bool {
	return slices.ContainsFunc(roots, func(r string) bool {
		return p == r || strings.HasPrefix(p, r+string(filepath.Separator))
	})
}

func short(s string) string {
	if r := []rune(s); len(r) > 300 {
		return string(r[:300]) + "…"
	}
	return s
}

// InspectFile is one thing in a folder offered as a skill.
type InspectFile struct {
	Path       string `json:"path"`
	Size       int64  `json:"size"`
	Executable bool   `json:"executable"`
	Script     bool   `json:"script"`
	Symlink    bool   `json:"symlink"`
	Link       string `json:"link"`
	Special    bool   `json:"special"`
	Ignored    bool   `json:"ignored"`
}

// Inspection is what Inspect found. Nothing has been installed or run.
type Inspection struct {
	Src         string            `json:"src"`
	Name        string            `json:"name"` // where it would be installed; "" if no valid one
	Description string            `json:"description"`
	Frontmatter map[string]string `json:"frontmatter"`
	// Preview is the first previewLines lines of SKILL.md's body.
	Preview          string        `json:"preview"`
	PreviewTruncated bool          `json:"previewTruncated"`
	Files            []InspectFile `json:"files"`
	FileCount        int           `json:"fileCount"`
	TotalSize        int64         `json:"totalSize"`
	// Token is the content hash: Install takes it back and refuses a folder
	// that no longer hashes to it.
	Token    string   `json:"token"`
	Warnings []string `json:"warnings"`
}

const previewLines = 40

// Inspect reads the local folder src (an absolute path holding SKILL.md) and
// describes it. It reads only: nothing is copied, run or fetched, and links
// and special files in it are listed but never opened.
func (s *Skills) Inspect(src string) (Inspection, error) {
	tree, err := scan(src)
	if err != nil {
		return Inspection{}, err
	}
	raw, _ := tree.File("SKILL.md")
	content := string(raw)
	fm := skills.Frontmatter(content)
	in := Inspection{
		Src:         filepath.Clean(src),
		Name:        skillName(fm["name"], src),
		Description: short(fm["description"]),
		Frontmatter: fm,
		FileCount:   tree.FileCount,
		TotalSize:   tree.TotalSize,
		Token:       tree.Hash,
		Files:       []InspectFile{},
		Warnings:    []string{},
	}
	in.Preview, in.PreviewTruncated = preview(skills.Body(content))
	var scripts, links int
	for _, e := range tree.Entries {
		in.Files = append(in.Files, InspectFile{e.Path, e.Size, e.Executable, e.Script, e.Symlink, e.Link, e.Special, e.Ignored})
		if e.Executable || e.Script {
			scripts++
		}
		if e.Symlink || e.Special {
			links++
		}
	}
	if scripts > 0 {
		in.Warnings = append(in.Warnings, fmt.Sprintf("%d archivo(s) ejecutables o scripts: léelos antes de instalar; orch no los ejecuta, pero el agente podría.", scripts))
	}
	if links > 0 {
		in.Warnings = append(in.Warnings, fmt.Sprintf("%d enlace(s) simbólicos o archivos especiales: no se leen ni se instalan.", links))
	}
	if in.Name == "" {
		in.Warnings = append(in.Warnings, "No hay un nombre válido (minúsculas, números y guiones) ni en el frontmatter ni en la carpeta: no se puede instalar.")
	}
	return in, nil
}

func scan(src string) (*skills.Tree, error) {
	if !filepath.IsAbs(src) {
		return nil, fmt.Errorf("%q no es una ruta absoluta", src)
	}
	info, err := os.Stat(src)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s no es una carpeta", src)
	}
	tree, err := skills.ScanDir(filepath.Clean(src))
	switch {
	case errors.Is(err, skills.ErrNoSkillMD):
		return nil, fmt.Errorf("%s no tiene SKILL.md en su raíz (debe ser un archivo normal, no un enlace)", src)
	case errors.Is(err, skills.ErrTooLarge):
		return nil, fmt.Errorf("%s es demasiado grande para ser una skill: %v", src, err)
	}
	return tree, err
}

func preview(body string) (string, bool) {
	lines := strings.Split(strings.TrimRight(body, "\n"), "\n")
	cut := len(lines) > previewLines
	if cut {
		lines = lines[:previewLines]
	}
	text := strings.Join(lines, "\n") + "\n"
	if r := []rune(text); len(r) > 4000 {
		text, cut = string(r[:4000]), true
	}
	return text, cut
}

// skillName is the folder name an inspected skill installs under: the
// frontmatter's name when it is already valid as is, else the source folder's
// name made valid, else "". The name is never used raw.
func skillName(fmName, src string) string {
	if skills.ValidName(fmName) {
		return fmName
	}
	var b strings.Builder
	for _, r := range strings.ToLower(filepath.Base(filepath.Clean(src))) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > 64 {
		name = strings.TrimRight(name[:64], "-")
	}
	if skills.ValidName(name) {
		return name
	}
	return ""
}

// InstallResult is what Install did.
type InstallResult struct {
	Name   string `json:"name"`
	Target string `json:"target"`
	Path   string `json:"path"`
	// State: "installed" | "updated" | "unchanged", or a refusal that wrote
	// nothing: "exists" (installed and different; needs force) and "reserved"
	// (the name is one of orch's own skills; needs force).
	State   string   `json:"state"`
	Skipped []string `json:"skipped"`
}

// Install copies the folder src into the target's skills folder (claude or
// codex), but only if src still hashes to token, the one Inspect returned: what
// was inspected is exactly what is installed. force overwrites an existing
// install of the same name, or takes a name orch's own skills use.
func (s *Skills) Install(token, src, target string, force bool) (InstallResult, error) {
	var tg skills.Target
	switch target {
	case "claude":
		tg = skills.TargetClaude
	case "codex":
		tg = skills.TargetCodex
	default:
		return InstallResult{}, fmt.Errorf("%q no admite carpetas de skills (claude y codex sí)", target)
	}
	tree, err := scan(src)
	if err != nil {
		return InstallResult{}, err
	}
	if token == "" || tree.Hash != token {
		return InstallResult{}, errors.New("la carpeta cambió desde que se inspeccionó: inspecciónala de nuevo antes de instalar")
	}
	raw, _ := tree.File("SKILL.md")
	name := skillName(skills.Frontmatter(string(raw))["name"], src)
	if name == "" {
		return InstallResult{}, errors.New("no hay un nombre válido para instalar esta skill")
	}
	res := InstallResult{Name: name, Target: target, Skipped: []string{}}
	if _, taken := skills.Get(name); taken && !force {
		res.State = "reserved"
		return res, nil
	}
	out, err := skills.InstallTree(tree, name, tg, skills.Options{ClaudeDir: s.claudeDir, CodexDir: s.codexDir, Force: force})
	if err != nil {
		return InstallResult{}, err
	}
	res.Path = out.Path
	res.Skipped = append(res.Skipped, out.Skipped...)
	switch out.Action {
	case skills.ActionInstalled:
		res.State = "installed"
	case skills.ActionUpdated:
		res.State = "updated"
	case skills.ActionUnchanged:
		res.State = "unchanged"
	default:
		res.State = "exists"
	}
	return res, nil
}

// AgentSkills is whether the skills this orch ships are in one agent's skills
// folder (Settings > Command line): what `orch install-skills --target
// <agent>` would find there.
type AgentSkills struct {
	Target string `json:"target"` // "claude" | "codex"
	Dir    string `json:"dir"`    // its skills folder
	// State: "installed" (every skill as shipped), "missing" (one or more
	// not there) or "different" (all there, one or more edited or of another
	// release: install-skills keeps those unless --force).
	State     string `json:"state"`
	Current   int    `json:"current"`
	Different int    `json:"different"`
	Total     int    `json:"total"`
}

// skillTargets are the agents whose skills folder is in the home, so one
// install serves every folder; opencode and cursor install per project.
var skillTargets = []skills.Target{skills.TargetClaude, skills.TargetCodex}

// OrchSkills is bound: AgentSkills for claude and codex. It only looks.
func (s *Skills) OrchSkills() []AgentSkills {
	embedded, _ := skills.List()
	opts := skills.Options{ClaudeDir: s.claudeDir, CodexDir: s.codexDir}
	out := make([]AgentSkills, 0, len(skillTargets))
	for _, target := range skillTargets {
		a := AgentSkills{Target: string(target), Total: len(embedded)}
		if target == skills.TargetClaude {
			a.Dir = s.claudeDir
		} else {
			a.Dir = s.codexDir
		}
		missing := 0
		for _, sk := range embedded {
			st, _, err := skills.StateOf(sk, target, opts)
			switch {
			case err != nil, st == skills.StateMissing:
				missing++
			case st == skills.StateCurrent:
				a.Current++
			default:
				a.Different++
			}
		}
		switch {
		case missing > 0 || len(embedded) == 0:
			a.State = "missing"
		case a.Different > 0:
			a.State = "different"
		default:
			a.State = "installed"
		}
		out = append(out, a)
	}
	return out
}

// InstallOrchSkills is bound: installs every skill this orch ships into each
// target (claude, codex), as `orch install-skills --target <t>` does: a copy
// already there and different is kept (no --force). It answers OrchSkills
// looked at again. The page calls it only on the person's click.
func (s *Skills) InstallOrchSkills(targets []string) ([]AgentSkills, error) {
	var tgs []skills.Target
	for _, t := range targets {
		i := slices.IndexFunc(skillTargets, func(st skills.Target) bool { return string(st) == t })
		if i < 0 {
			return nil, fmt.Errorf("%q has no skills folder in your home: give claude or codex (orch install-skills --target opencode|cursor installs into a project)", t)
		}
		tgs = append(tgs, skillTargets[i])
	}
	embedded, err := skills.List()
	if err != nil {
		return nil, err
	}
	opts := skills.Options{ClaudeDir: s.claudeDir, CodexDir: s.codexDir}
	for _, target := range tgs {
		for _, sk := range embedded {
			if _, err := skills.Install(sk, target, opts); err != nil {
				return nil, err
			}
		}
	}
	return s.OrchSkills(), nil
}
