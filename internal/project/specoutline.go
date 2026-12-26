package project

import (
	"errors"
	"regexp"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/graph"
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
)

// SpecOutline reads phase and package titles from the specs the tasks point
// at. A task with no specRef, or a spec that is not there, contributes
// nothing; a spec that exists and cannot be read is an error, because that is
// a broken project rather than an absent spec. The error comes with the titles
// of the specs that could be read, for a caller that only shows them.
//
// A specRef is tried under spec_root first and then as written, because
// specs from before bug 12 carry the `specs/` prefix themselves.
func SpecOutline(projectRoot, specRoot string, tasks []model.Task) (Outline, error) {
	out := Outline{Phases: map[int]string{}, Packages: map[string]string{}}
	seen := map[string]bool{}
	var unread []error
	for _, t := range tasks {
		file, _, _ := strings.Cut(t.SpecRef, "#")
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		data, _, found, err := readSpec(projectRoot, specRoot, file)
		if err != nil {
			unread = append(unread, err)
			continue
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
	return out, errors.Join(unread...)
}

// PackageKey is graph.PackageKey: the "<phase>.<package>" of a task id, or "".
func PackageKey(taskID string) string { return graph.PackageKey(taskID) }
