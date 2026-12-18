package skills

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Caps on a skill folder installed from outside orch. A skill is a few
// markdown files and maybe scripts; anything past these is not one.
const (
	MaxFiles      = 200
	MaxFileBytes  = 1 << 20
	MaxTotalBytes = 5 << 20
	maxDepth      = 8
)

var (
	// ErrNoSkillMD means the folder has no regular SKILL.md at its top.
	ErrNoSkillMD = errors.New("skills: the folder has no SKILL.md (a regular file, not a link)")
	// ErrTooLarge means the folder is past MaxFiles, MaxFileBytes or MaxTotalBytes.
	ErrTooLarge = errors.New("skills: the folder is too large to be a skill")
)

var nameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// ValidName reports whether name can be a skill's folder name: lowercase
// letters, digits and dashes, not starting with a dash, at most 64 bytes.
// It has no dot, slash or backslash, so it can never climb out of a skills
// folder.
func ValidName(name string) bool { return len(name) <= 64 && nameRE.MatchString(name) }

// scriptExt are extensions flagged as scripts for the person to look at
// before installing; a "#!" first line flags the rest.
var scriptExt = map[string]bool{
	".sh": true, ".bash": true, ".zsh": true, ".fish": true, ".py": true, ".rb": true, ".pl": true,
	".js": true, ".mjs": true, ".cjs": true, ".ts": true, ".ps1": true, ".bat": true, ".cmd": true,
	".command": true, ".php": true, ".lua": true,
}

// TreeEntry is one thing found in a skill folder.
type TreeEntry struct {
	Path       string // slash-separated, relative to the folder
	Size       int64
	Executable bool   // any execute bit
	Script     bool   // a script by extension or "#!" line
	Symlink    bool   // never read, never installed
	Link       string // where a symlink points (display only)
	Special    bool   // a device, socket or pipe: never opened, never installed
	Ignored    bool   // .git and .DS_Store: not read, not installed
}

// Tree is a skill folder read once into memory: what ScanDir inspected is the
// very bytes InstallTree writes, so nothing can change between the two.
type Tree struct {
	Entries   []TreeEntry
	FileCount int   // regular files read
	TotalSize int64 // their bytes
	// Hash is a SHA-256 over every entry's path, kind, executable bit, size
	// and content, in path order.
	Hash string

	data map[string][]byte
	mode map[string]fs.FileMode
}

// File is a regular file's content, as read by ScanDir.
func (t *Tree) File(rel string) ([]byte, bool) {
	b, ok := t.data[rel]
	return b, ok
}

// ScanDir reads the folder src (which must hold SKILL.md) without running or
// following anything in it: every read goes through an os.Root, symlinks and
// special files are listed but never opened, and the caps above bound it.
func ScanDir(src string) (*Tree, error) {
	root, err := os.OpenRoot(src)
	if err != nil {
		return nil, fmt.Errorf("skills: open %s: %w", src, err)
	}
	defer func() { _ = root.Close() }()
	t := &Tree{data: map[string][]byte{}, mode: map[string]fs.FileMode{}}
	if err := t.walk(root, ".", 0); err != nil {
		return nil, err
	}
	if _, ok := t.data["SKILL.md"]; !ok {
		return nil, ErrNoSkillMD
	}
	sort.Slice(t.Entries, func(i, j int) bool { return t.Entries[i].Path < t.Entries[j].Path })
	h := sha256.New()
	for _, e := range t.Entries {
		switch {
		case e.Symlink:
			_, _ = fmt.Fprintf(h, "L\x00%s\x00%s\x00", e.Path, e.Link)
		case e.Special || e.Ignored:
			_, _ = fmt.Fprintf(h, "S\x00%s\x00", e.Path)
		default:
			_, _ = fmt.Fprintf(h, "F\x00%s\x00%t\x00%d\x00", e.Path, e.Executable, e.Size)
			h.Write(t.data[e.Path])
			h.Write([]byte{0})
		}
	}
	t.Hash = hex.EncodeToString(h.Sum(nil))
	return t, nil
}

func (t *Tree) walk(root *os.Root, dir string, depth int) error {
	if depth > maxDepth {
		return fmt.Errorf("%w: folders nested more than %d deep", ErrTooLarge, maxDepth)
	}
	d, err := root.Open(dir)
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return err
	}
	for _, de := range entries {
		rel := de.Name()
		if dir != "." {
			rel = path.Join(dir, de.Name())
		}
		if len(t.Entries) >= MaxFiles {
			return fmt.Errorf("%w: more than %d entries", ErrTooLarge, MaxFiles)
		}
		info, err := root.Lstat(rel)
		if err != nil {
			return err
		}
		mode := info.Mode()
		switch {
		case mode&fs.ModeSymlink != 0:
			link, _ := root.Readlink(rel)
			if len(link) > 512 {
				link = link[:512]
			}
			t.Entries = append(t.Entries, TreeEntry{Path: rel, Symlink: true, Link: link})
		case de.Name() == ".git" || de.Name() == ".DS_Store":
			t.Entries = append(t.Entries, TreeEntry{Path: rel, Ignored: true})
		case mode.IsDir():
			if err := t.walk(root, rel, depth+1); err != nil {
				return err
			}
		case mode.IsRegular():
			if info.Size() > MaxFileBytes {
				return fmt.Errorf("%w: %s is %d bytes (the cap is %d)", ErrTooLarge, rel, info.Size(), MaxFileBytes)
			}
			if t.TotalSize+info.Size() > MaxTotalBytes {
				return fmt.Errorf("%w: more than %d bytes in all", ErrTooLarge, MaxTotalBytes)
			}
			data, err := root.ReadFile(rel)
			if err != nil {
				return err
			}
			if int64(len(data)) > MaxFileBytes {
				return fmt.Errorf("%w: %s grew while being read", ErrTooLarge, rel)
			}
			t.TotalSize += int64(len(data))
			t.FileCount++
			t.data[rel] = data
			t.mode[rel] = mode.Perm()
			t.Entries = append(t.Entries, TreeEntry{
				Path:       rel,
				Size:       int64(len(data)),
				Executable: mode.Perm()&0o111 != 0,
				Script:     scriptExt[strings.ToLower(path.Ext(rel))] || bytes.HasPrefix(data, []byte("#!")),
			})
		default:
			t.Entries = append(t.Entries, TreeEntry{Path: rel, Special: true})
		}
	}
	return nil
}

// DirResult is the outcome of installing a skill folder.
type DirResult struct {
	Result
	// Skipped are the entries left out: symlinks, special files, .git.
	Skipped []string
}

// InstallDir copies the skill folder srcDir into the target's skills folder
// as <name>. See InstallTree.
func InstallDir(srcDir, name string, target Target, opts Options) (DirResult, error) {
	t, err := ScanDir(srcDir)
	if err != nil {
		return DirResult{}, err
	}
	return InstallTree(t, name, target, opts)
}

// InstallTree writes t into the target's skills folder (only claude and codex
// take a folder) as <name>/. Every write goes through an os.Root opened on
// that skills folder, so nothing leaves it; name must pass ValidName; symlinks
// in the source are never installed and a symlink where a file would go is an
// error. Like Install, an existing install that differs is skipped unless
// opts.Force, and with Force the files of t overwrite their namesakes (files
// the old install had and t does not stay). File modes are kept, minus group
// and other write.
func InstallTree(t *Tree, name string, target Target, opts Options) (DirResult, error) {
	if !ValidName(name) {
		return DirResult{}, fmt.Errorf("skills: %q is not a valid skill name (lowercase letters, digits and dashes)", name)
	}
	var base string
	switch target {
	case TargetClaude:
		base = opts.claudeDir()
	case TargetCodex:
		base = opts.codexDir()
	default:
		return DirResult{}, fmt.Errorf("skills: target %q does not take a skill folder (claude and codex do)", target)
	}
	res := DirResult{Result: Result{Skill: name, Target: target, Path: filepath.Join(base, name)}}
	for _, e := range t.Entries {
		if e.Symlink || e.Special || e.Ignored {
			res.Skipped = append(res.Skipped, e.Path)
		}
	}

	if !opts.DryRun {
		if err := os.MkdirAll(base, 0o750); err != nil {
			return DirResult{}, fmt.Errorf("skills: create %s: %w", base, err)
		}
	}
	root, err := os.OpenRoot(base)
	switch {
	case err == nil:
		defer func() { _ = root.Close() }()
	case errors.Is(err, fs.ErrNotExist) && opts.DryRun:
		res.Action = ActionInstalled
		return res, nil
	default:
		return DirResult{}, fmt.Errorf("skills: open %s: %w", base, err)
	}

	info, err := root.Lstat(name)
	switch {
	case err == nil:
		if info.Mode()&fs.ModeSymlink != 0 || !info.IsDir() {
			return DirResult{}, fmt.Errorf("skills: %s is a link or not a folder; orch does not write through it", res.Path)
		}
		if t.sameAs(root, name) {
			res.Action = ActionUnchanged
			return res, nil
		}
		if !opts.Force {
			res.Action = ActionSkipped
			return res, nil
		}
		res.Action = ActionUpdated
	case errors.Is(err, fs.ErrNotExist):
		res.Action = ActionInstalled
	default:
		return DirResult{}, err
	}
	if opts.DryRun {
		return res, nil
	}

	if err := root.MkdirAll(name, 0o750); err != nil {
		return DirResult{}, err
	}
	for _, e := range t.Entries {
		data, ok := t.data[e.Path]
		if !ok {
			continue
		}
		dest := path.Join(name, e.Path)
		if err := root.MkdirAll(path.Dir(dest), 0o750); err != nil {
			return DirResult{}, err
		}
		if li, err := root.Lstat(dest); err == nil && li.Mode()&fs.ModeSymlink != 0 {
			return DirResult{}, fmt.Errorf("skills: %s is a link; orch does not write through it", filepath.Join(base, dest))
		}
		perm := t.mode[e.Path]&0o755 | 0o600
		if err := root.WriteFile(dest, data, perm); err != nil {
			return DirResult{}, fmt.Errorf("skills: write %s: %w", filepath.Join(base, dest), err)
		}
		if err := root.Chmod(dest, perm); err != nil {
			return DirResult{}, err
		}
	}
	return res, nil
}

// sameAs reports whether every file of t is in dir with the same bytes and
// the same executable bit.
func (t *Tree) sameAs(root *os.Root, dir string) bool {
	for rel, data := range t.data {
		p := path.Join(dir, rel)
		info, err := root.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return false
		}
		have, err := root.ReadFile(p)
		if err != nil || !bytes.Equal(have, data) {
			return false
		}
		if (info.Mode().Perm()&0o111 != 0) != (t.mode[rel]&0o111 != 0) {
			return false
		}
	}
	return true
}

// State is one embedded skill in one target.
type State string

const (
	StateCurrent   State = "current"   // installed, and the content this orch embeds
	StateMissing   State = "missing"   // not installed
	StateDifferent State = "different" // installed, but other content
)

// StateOf says what `orch install-skills --dry-run` would find for sk in
// target, and the path it would write: nothing is written.
func StateOf(sk Skill, target Target, opts Options) (State, string, error) {
	opts.DryRun, opts.Force = true, false
	res, err := Install(sk, target, opts)
	if err != nil {
		return "", "", err
	}
	switch res.Action {
	case ActionUnchanged:
		return StateCurrent, res.Path, nil
	case ActionInstalled:
		return StateMissing, res.Path, nil
	default:
		return StateDifferent, res.Path, nil
	}
}

// Frontmatter is the top-level `key: value` pairs of content's YAML
// frontmatter (quotes stripped; a `>` or `|` value is its indented lines
// joined by spaces). It is not a YAML parser: nested values are left out.
func Frontmatter(content string) map[string]string {
	content = strings.ReplaceAll(content, "\r\n", "\n")
	out := map[string]string{}
	if !strings.HasPrefix(content, "---\n") {
		return out
	}
	end := strings.Index(content[4:], "\n---")
	if end == -1 {
		return out
	}
	lines := strings.Split(content[4:4+end], "\n")
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		key, val, ok := strings.Cut(line, ":")
		if !ok || line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' || strings.ContainsAny(key, " \t") {
			continue
		}
		val = strings.TrimSpace(val)
		if strings.HasPrefix(val, ">") || strings.HasPrefix(val, "|") {
			var parts []string
			for i+1 < len(lines) && (lines[i+1] == "" || lines[i+1][0] == ' ' || lines[i+1][0] == '\t') {
				i++
				if p := strings.TrimSpace(lines[i]); p != "" {
					parts = append(parts, p)
				}
			}
			val = strings.Join(parts, " ")
		} else if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
			val = val[1 : len(val)-1]
		}
		out[key] = val
	}
	return out
}

// Body is content without its frontmatter.
func Body(content string) string { return body(strings.ReplaceAll(content, "\r\n", "\n")) }
