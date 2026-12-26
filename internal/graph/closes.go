package graph

// Which task closes a package or a phase (F30). The end-to-end suite runs when
// one does, so it is asked often: it is pure, and linear in the DAG.
//
// A package is only part of an id, F<n>.<pkg>.T<n>; a phase is model.Task's
// Phase. A package's closing task depends, directly or through others, on
// every other task of its package; a phase's, on every other task of its
// phase. Only an id of that form closes anything.

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// The kinds CheckClosers can emit.
const (
	KindCloserMissing = "e2e.closer_missing"
	KindCloserRoute   = "e2e.closer_route"
	KindCloserModel   = "e2e.closer_model"
)

var taskIDForm = regexp.MustCompile(`^F(\d+)\.(\d+)\.T\d+$`)

// PackageKey is the "<phase>.<package>" a task id like F6.1.T3 belongs to, or
// "" for an id outside the atomizer's scheme (a synced issue, a hand-added
// task). It is what project.PackageKey says, which graph cannot import.
func PackageKey(taskID string) string {
	m := taskIDForm.FindStringSubmatch(taskID)
	if m == nil {
		return ""
	}
	return m[1] + "." + m[2]
}

// Closes reports whether the task with this id closes its package and its
// phase. An id of another form, or of no task, closes neither.
func Closes(tasks []model.Task, id string) (pkg, phase bool) {
	key := PackageKey(id)
	if key == "" {
		return false, false
	}
	d := newDeps(tasks)
	at, ok := d.index[id]
	if !ok {
		return false, false
	}
	reached := d.reach(at)
	pkg, phase = true, true
	for i, t := range tasks {
		if reached[i] {
			continue
		}
		if PackageKey(t.ID) == key {
			pkg = false
		}
		if t.Phase == tasks[at].Phase {
			phase = false
		}
	}
	return pkg, phase
}

// Unit is a phase that has packages, or one of those packages.
type Unit struct {
	Phase int
	// Package is the PackageKey, or "" for the phase itself.
	Package string
	// Tasks are the ids it holds, in the order of tasks.
	Tasks []string
	// Closer is the id of its closing task, or "" when it has none.
	Closer string
}

// Units are the phases that have a package, in order, each followed by its
// packages. A phase with no id of the form F<n>.<pkg>.T<n> is left out: nothing
// is expected to close it. A package is listed under the phase of its first
// task.
func Units(tasks []model.Task) []Unit {
	d := newDeps(tasks)
	rank := d.ranks()

	phases := map[int][]int{}
	packages := map[string][]int{}
	var keys []string
	hasPackage := map[int]bool{}
	for i, t := range tasks {
		phases[t.Phase] = append(phases[t.Phase], i)
		if key := PackageKey(t.ID); key != "" {
			if packages[key] == nil {
				keys = append(keys, key)
			}
			packages[key] = append(packages[key], i)
			hasPackage[t.Phase] = true
		}
	}

	unit := func(phase int, key string, members []int) Unit {
		u := Unit{Phase: phase, Package: key, Tasks: make([]string, len(members))}
		// A closing task depends on all the others, so it comes after all of
		// them: only the last one in dependency order can be it.
		last := members[0]
		for n, i := range members {
			u.Tasks[n] = tasks[i].ID
			if rank[i] > rank[last] {
				last = i
			}
		}
		if PackageKey(tasks[last].ID) == "" {
			return u
		}
		reached := d.reach(last)
		for _, i := range members {
			if !reached[i] {
				return u
			}
		}
		u.Closer = tasks[last].ID
		return u
	}

	var out []Unit
	for phase, members := range phases {
		if hasPackage[phase] {
			out = append(out, unit(phase, "", members))
		}
	}
	for _, key := range keys {
		members := packages[key]
		out = append(out, unit(tasks[members[0]].Phase, key, members))
	}
	slices.SortFunc(out, func(a, b Unit) int {
		// Numeric order of the package: "1.2" before "1.10".
		return cmp.Or(cmp.Compare(a.Phase, b.Phase), cmp.Compare(len(a.Package), len(b.Package)),
			strings.Compare(a.Package, b.Package))
	})
	return out
}

// PhaseComplete reports whether the phase has all its closing tasks: its own
// and one per package that has a task in it. A phase with no package has none.
func PhaseComplete(tasks []model.Task, phase int) bool {
	in := map[string]bool{}
	for _, t := range tasks {
		if t.Phase == phase {
			if key := PackageKey(t.ID); key != "" {
				in[key] = true
			}
		}
	}
	complete := false
	for _, u := range Units(tasks) {
		if (u.Package == "" && u.Phase == phase) || in[u.Package] {
			if u.Closer == "" {
				return false
			}
			complete = true
		}
	}
	return complete
}

// CheckClosers is what `orch validate` says about closing tasks in a project
// that runs E2E by moment (verify.e2e_smoke): a warning for each package or
// phase without one, an error for one whose route is small or is neither claude
// nor codex, and advice for a claude one that is not Sonnet. route looks a
// task's model up in model_router.yaml; a model with no route is Validate's to
// report.
func CheckClosers(tasks []model.Task, route func(key string) (model.RouteEntry, bool)) (problems, advice []Problem) {
	closes := map[string][]string{}
	for _, u := range Units(tasks) {
		name := fmt.Sprintf("phase %d", u.Phase)
		if u.Package != "" {
			name = "package F" + u.Package
		}
		if u.Closer != "" {
			closes[u.Closer] = append(closes[u.Closer], name)
			continue
		}
		problems = append(problems, Problem{
			Field: "dependencies",
			Kind:  KindCloserMissing,
			Message: fmt.Sprintf("%s has no closing task, so every task of phase %d runs the full E2E suite (verify.e2e)",
				name, u.Phase),
			Remediation: ref("Make one of its tasks depend on the others, in its spec or in tasks.json."),
			Severity:    SeverityWarn,
		})
	}

	for _, t := range tasks {
		names := closes[t.ID]
		if names == nil {
			continue
		}
		delete(closes, t.ID) // once, also with a repeated id
		entry, ok := route(t.Model)
		if !ok {
			continue
		}
		// Units lists a phase before its packages; the message says them the
		// other way round, and each in order.
		slices.SortStableFunc(names, func(a, b string) int { return strings.Compare(a[:2], b[:2]) })
		p := Problem{TaskID: ref(t.ID), Field: "model"}
		what := "closes " + strings.Join(names, " and ")
		switch {
		case entry.Backend != model.BackendClaude && entry.Backend != model.BackendCodex:
			p.Message = fmt.Sprintf("%s, and a closing task takes a claude or codex route: %s uses %s",
				what, t.Model, entry.Backend)
		case entry.SmallTasks():
			p.Message = fmt.Sprintf("%s, and a closing task takes no small route: %s has task_size: small", what, t.Model)
		case entry.Backend == model.BackendClaude && !strings.Contains(strings.ToLower(entry.CLIModel), "sonnet"):
			p.Kind, p.Severity = KindCloserModel, SeverityAdvice
			p.Message = fmt.Sprintf("%s on %s; Claude Sonnet is the usual model for a closing task", what, entry.CLIModel)
			advice = append(advice, p)
			continue
		default:
			continue
		}
		p.Kind, p.Severity = KindCloserRoute, SeverityError
		p.Remediation = ref("Change the task's model, or the route in model_router.yaml.")
		problems = append(problems, p)
	}
	return problems, advice
}

// deps is the DAG as indexes into the tasks. A dependency on no task is left
// out.
type deps struct {
	index map[string]int
	on    [][]int
}

func newDeps(tasks []model.Task) deps {
	d := deps{index: make(map[string]int, len(tasks)), on: make([][]int, len(tasks))}
	for i, t := range tasks {
		d.index[t.ID] = i
	}
	for i, t := range tasks {
		for _, dep := range t.Dependencies {
			if j, ok := d.index[dep]; ok {
				d.on[i] = append(d.on[i], j)
			}
		}
	}
	return d
}

// reach is which tasks from depends on, directly or through others, itself
// included.
func (d deps) reach(from int) []bool {
	seen := make([]bool, len(d.on))
	seen[from] = true
	for queue := []int{from}; len(queue) > 0; {
		i := queue[len(queue)-1]
		queue = queue[:len(queue)-1]
		for _, j := range d.on[i] {
			if !seen[j] {
				seen[j] = true
				queue = append(queue, j)
			}
		}
	}
	return seen
}

// ranks numbers the tasks in dependency order: each above everything it depends
// on. The tasks of a cycle, which Validate refuses, keep rank 0.
func (d deps) ranks() []int {
	waiting := make([]int, len(d.on))
	after := make([][]int, len(d.on))
	var ready []int
	for i, on := range d.on {
		waiting[i] = len(on)
		for _, j := range on {
			after[j] = append(after[j], i)
		}
		if len(on) == 0 {
			ready = append(ready, i)
		}
	}
	rank := make([]int, len(d.on))
	for n := 1; len(ready) > 0; n++ {
		i := ready[len(ready)-1]
		ready = ready[:len(ready)-1]
		rank[i] = n
		for _, k := range after[i] {
			if waiting[k]--; waiting[k] == 0 {
				ready = append(ready, k)
			}
		}
	}
	return rank
}
