package project

import (
	"regexp"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// Outline is what the specs name that tasks.json does not: every phase and
// every package, by the titles people read.
type Outline struct {
	// Phases maps a phase number to its `# F<n> — <title>` title.
	Phases map[int]string
	// Packages maps "<phase>.<package>" to its `## F<n>.<k> — <title>` title,
	// with a leading "Package: " dropped.
	Packages map[string]string
}

var (
	phaseHeader   = regexp.MustCompile(`^#\s+F(\d+)\s*[—–:-]\s*(.+?)\s*$`)
	packageHeader = regexp.MustCompile(`^##\s+F(\d+)\.(\d+)\s*[—–:-]\s*(?:Package:\s*)?(.+?)\s*$`)
	packageID     = regexp.MustCompile(`^F(\d+)\.(\d+)\.T\d+$`)
)

// SpecOutline reads phase and package titles from the specs the tasks point
// at. A task with no specRef, or a spec that is not there, contributes
// nothing; a spec that exists and cannot be read is an error, because that is
// a broken project rather than an absent spec.
//
// A specRef is tried under spec_root first and then as written, because
// specs from before bug 12 carry the `specs/` prefix themselves.
func SpecOutline(projectRoot, specRoot string, tasks []model.Task) (Outline, error) {
	out := Outline{Phases: map[int]string{}, Packages: map[string]string{}}
	seen := map[string]bool{}
	for _, t := range tasks {
		file, _, _ := strings.Cut(t.SpecRef, "#")
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		data, _, found, err := readSpec(projectRoot, specRoot, file)
		if err != nil {
			return Outline{}, err
		}
		if !found {
			continue
		}
		// A header quoted in a code fence names nothing, as in the parser.
		inFence := false
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimRight(line, "\r")
			if strings.HasPrefix(strings.TrimSpace(line), "```") {
				inFence = !inFence
				continue
			}
			if inFence {
				continue
			}
			if m := phaseHeader.FindStringSubmatch(line); m != nil {
				n, _ := strconv.Atoi(m[1])
				if _, ok := out.Phases[n]; !ok {
					out.Phases[n] = m[2]
				}
			} else if m := packageHeader.FindStringSubmatch(line); m != nil {
				key := m[1] + "." + m[2]
				if _, ok := out.Packages[key]; !ok {
					out.Packages[key] = m[3]
				}
			}
		}
	}
	return out, nil
}

// PackageKey is the "<phase>.<package>" a task id like F6.1.T3 belongs to, or
// "" for an id outside the atomizer's scheme (a synced issue, a hand-added
// task).
func PackageKey(taskID string) string {
	m := packageID.FindStringSubmatch(taskID)
	if m == nil {
		return ""
	}
	return m[1] + "." + m[2]
}
