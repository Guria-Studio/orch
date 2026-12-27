// Package acpgate is what a person approved of the agents orch runs over the
// Agent Client Protocol. The bridge allows everything such an agent asks for,
// and a project's files choose both which tasks go to one and the command
// that runs it (acp.agents), so in a folder where the person has answered the
// claude permissions (internal/grants) no unattended run starts an agent they
// did not approve, with that command.
//
// The record is ~/.orch/approvals.json (internal/approvals), written only by
// `orch approve acp` and the desktop app's window.
//
// What is pinned is the command as resolved, the project's origin, the content
// of the files outside the project that the command names, and for a JavaScript
// package runner the .npmrc where it runs. What it downloads or finds on PATH
// is not: docs/CONFIG.md says what that leaves.
package acpgate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
)

// Agent is one ACP agent in one project.
type Agent struct {
	Agent string `json:"agent"`
	// Command is what runs it, as shown to the person.
	Command  string `json:"command"`
	Approved bool   `json:"approved"`
	// Required says an unapproved agent is held here, not only warned about.
	Required     bool     `json:"required"`
	BlockedTasks []string `json:"blocked_tasks"`
	Sentence     string   `json:"sentence"`
	// Pin is what an approval of what is shown is of.
	Pin            string `json:"pin"`
	ApproveCommand string `json:"approve_command"`
	// Problem is why it cannot be approved, "" when it can.
	Problem string `json:"problem,omitempty"`
	// Left: the person left this command unapproved. MayRunProjectFiles: orch
	// cannot tell whether the program runs files of the project.
	Left               bool `json:"left"`
	MayRunProjectFiles bool `json:"may_run_project_files"`
	// ProblemCode names the cause (acp.Problem*), ProblemParams what it is
	// about.
	ProblemCode   string            `json:"problem_code,omitempty"`
	ProblemParams map[string]string `json:"problem_params,omitempty"`

	key, origin string
	// hidden: a record is there and may not be read.
	hidden bool
	// Runner: the command runs a package (acp.PackageRunner).
	Runner bool `json:"-"`
}

// Held reports whether an unattended run must not start this agent.
func (a Agent) Held() bool { return a.Required && !a.Approved }

// Fail says why the agent cannot be approved.
func (a *Agent) Fail(err error) {
	a.Problem, a.Pin = err.Error(), ""
	a.ProblemCode, a.ProblemParams = acp.CauseOf(err)
}

// HeldWith is Held for the bridge, which the engine hands the pin it checked:
// where the records cannot be read, as in a sandbox, the command of that pin
// is the one the engine let through. Records that can be read decide.
func (a Agent) HeldWith(pin string) bool {
	return a.Held() && (!a.hidden || pin == "" || pin != a.Pin)
}

// Leave records that the person leaves these agents unapproved in root,
// whether or not they could be approved: one the config does not have yet is
// held once it does. Only a person's command or screen may call it.
func Leave(ctx context.Context, root, configPath string, agents []string) error {
	left := map[string]approvals.ACP{}
	for _, agent := range agents {
		a, err := Inspect(ctx, root, root, configPath, agent)
		if err != nil {
			a = Broken(root, agent, err)
		}
		if agent == "" {
			continue
		}
		left[agent] = approvals.ACP{Origin: a.origin, Command: a.Command, Pin: a.Pin}
	}
	key, err := approvals.ProjectKey(root)
	if err != nil {
		return err
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	return approvals.LeaveACP(path, key, left, time.Now())
}

// Why is what is said of a held agent: what is wrong and the way out.
func (a Agent) Why() string {
	if a.Problem != "" {
		return fmt.Sprintf("ACP agent %s cannot be approved: %s", approvals.Printable(a.Agent), a.Problem)
	}
	why := "is not approved"
	if a.hidden {
		// In a sandbox, without the pin of this command from the engine.
		why = "cannot be checked (its approvals cannot be read here, and no pin of this command was handed over), so it counts as not approved"
	}
	return fmt.Sprintf("ACP agent %s %s, and orch would allow everything it asks for: run `%s`",
		approvals.Printable(a.Agent), why, a.ApproveCommand)
}

// Configured is the acp.agents of the project at root, from the config at
// configPath ("" for the default one). No file is none; one that does not load
// is an error, never the registry's command instead.
func Configured(root, configPath string) (map[string][]string, error) {
	paths, err := config.ResolvePaths(root, "", configPath)
	if err != nil {
		return nil, err
	}
	f, err := os.Open(paths.ConfigYAML) // #nosec G304 -- the project's own config path
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, unreadableConfig(paths.ConfigYAML, fmt.Errorf("reading acp.agents: %w", err))
	}
	_ = f.Close()
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return nil, unreadableConfig(paths.ConfigYAML, fmt.Errorf("reading acp.agents from %s: %w", paths.ConfigYAML, err))
	}
	return res.Config.ACP.Agents, nil
}

func unreadableConfig(path string, err error) error {
	return acp.Coded(acp.ProblemConfigUnreadable, "path", approvals.Printable(path), err)
}

// Required reports whether the person has answered the claude permissions for
// the folder. A record that cannot be read counts as answered.
func Required(root string) bool {
	claude, _ := answered(root)
	return claude
}

// answered is Required, and whether the record is there and may not be read.
func answered(root string) (yes, hidden bool) {
	path, err := grants.Path()
	if err != nil {
		return true, false
	}
	st, err := grants.Check(path, root, false)
	return err != nil || st.Answered, errors.Is(err, fs.ErrPermission)
}

// Inspect is the agent of the project at root, as it would run in dir.
func Inspect(ctx context.Context, root, dir, configPath, agent string) (Agent, error) {
	configured, err := Configured(root, configPath)
	if err != nil {
		return Agent{}, err
	}
	reg, _ := acp.EmbeddedRegistry()
	argv, err := acp.Command(agent, configured, reg, acp.LookPath)
	if err != nil {
		return Broken(root, agent, err), nil
	}
	return Check(ctx, root, dir, agent, argv), nil
}

// base is the agent before its command is known: whether the folder holds the
// unapproved (claude's permissions or a decision on an ACP agent answered
// there), and the record to approve it by.
func base(root, agent string) (Agent, approvals.File, string) {
	a := Agent{Agent: agent, BlockedTasks: []string{}, ApproveCommand: "orch approve acp " + agent}
	claude, hidden := answered(root)
	var f approvals.File
	key, err := approvals.ProjectKey(root)
	if err != nil {
		key = ""
	}
	path, err := approvals.Path()
	if err == nil {
		err = approvals.Outside(path, key)
	}
	if err == nil {
		f, err = approvals.Load(path)
	}
	// A record that cannot be used approves nothing and counts as answered;
	// approving says why.
	if err != nil {
		f = approvals.File{}
	}
	a.hidden = hidden || errors.Is(err, fs.ErrPermission)
	a.Required = claude || err != nil || f.ACPAnsweredIn(key)
	a.Left = f.ACPLeftOut(key, "", agent, "")
	return a, f, key
}

// Broken is an agent that could not be looked at.
func Broken(root, agent string, err error) Agent {
	a, _, _ := base(root, agent)
	a.Fail(err)
	return a
}

// Check is Inspect for a command already resolved: the one about to run.
func Check(ctx context.Context, root, dir, agent string, argv []string) Agent {
	a, f, key := base(root, agent)
	a.Command, a.Runner = shown(argv), acp.PackageRunner(argv)
	if err := approvals.ValidACP(agent); err != nil {
		a.Fail(acp.Coded(acp.ProblemInvalidAgent, "", "", err))
		return a
	}
	var err error
	if key == "" {
		key, err = approvals.ProjectKey(root)
	}
	if err == nil {
		a.key = key
		a.origin, err = approvals.Origin(ctx, key)
	}
	if err == nil {
		a.Pin, err = pin(key, dir, a.origin, agent, argv)
	}
	var outside bool
	if err == nil {
		outside, err = runsOutside(argv)
	}
	if err != nil {
		a.Fail(err)
		return a
	}
	a.MayRunProjectFiles = !outside
	a.Sentence = approvals.ACPSentence(agent, a.Command)
	if a.MayRunProjectFiles {
		a.Sentence += " orch cannot know whether this program runs files of the project."
	}
	a.Approved = f.ACPApproved(key, a.origin, agent, a.Pin)
	a.Left = f.ACPLeftOut(key, a.origin, agent, a.Pin)
	return a
}

// Approve records the person's yes to what was shown to them with this pin.
// Only a person's command or screen may call it.
func Approve(ctx context.Context, root, agent, shownPin string) error {
	return ApproveIn(ctx, root, "", agent, shownPin)
}

// ApproveIn is Approve with the run's config file.
func ApproveIn(ctx context.Context, root, configPath, agent, shownPin string) error {
	a, err := Inspect(ctx, root, root, configPath, agent)
	if err != nil {
		return err
	}
	if a.Problem != "" {
		return errors.New(a.Problem)
	}
	if a.Pin != shownPin {
		return errors.New("what would be approved changed since it was shown: look again")
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	return approvals.ApproveACP(path, a.key, agent, approvals.ACP{Origin: a.origin, Command: a.Command, Pin: a.Pin}, time.Now())
}

// Revoke takes the agent's approval back.
func Revoke(root, agent string) error {
	key, err := approvals.ProjectKey(root)
	if err != nil {
		return err
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	return approvals.RevokeACP(path, key, agent, time.Now())
}

// Use is a task routed to an agent; Task is "" for an agent that a route only
// falls back to.
type Use struct{ Task, Agent string }

// Agents are the agents of uses, sorted, with the tasks each one holds.
func Agents(ctx context.Context, root, configPath string, uses []Use) []Agent {
	tasks := map[string][]string{}
	for _, u := range uses {
		if _, ok := tasks[u.Agent]; !ok {
			tasks[u.Agent] = []string{}
		}
		if u.Task != "" {
			tasks[u.Agent] = append(tasks[u.Agent], u.Task)
		}
	}
	names := make([]string, 0, len(tasks))
	for n := range tasks {
		names = append(names, n)
	}
	slices.Sort(names)
	out := []Agent{}
	for _, n := range names {
		a, err := Inspect(ctx, root, root, configPath, n)
		if err != nil {
			a = Broken(root, n, err)
		}
		if a.Held() {
			a.BlockedTasks = append(a.BlockedTasks, tasks[n]...)
		}
		if len(tasks[n]) == 0 && a.Sentence != "" {
			a.Sentence += " No task is routed to it: a run can reach it by escalation, failover or handover_to."
		}
		out = append(out, a)
	}
	return out
}

// packageRunners read the .npmrc of the folder they run in, which can send
// them to another registry for the same package and version.
var packageRunners = []string{"npx", "npm", "pnpm", "yarn", "bun", "bunx"}

// pin is the digest of an approval of argv run in dir. It refuses a command
// that runs a file of the project: that file can change after the approval,
// and each task runs its own checkout's copy.
func pin(root, dir, origin, agent string, argv []string) (string, error) {
	m := struct {
		Agent  string            `json:"agent"`
		Origin string            `json:"origin"`
		Argv   []string          `json:"argv"`
		Files  map[string]string `json:"files"`
		Npmrc  string            `json:"npmrc"`
	}{Agent: agent, Origin: origin, Argv: argv, Files: map[string]string{}}
	for i, arg := range argv {
		values := []string{arg}
		if _, v, ok := strings.Cut(arg, "="); ok && i > 0 {
			values = append(values, v)
		}
		for _, v := range values {
			// The program without a slash is looked up on PATH.
			if v == "" || v == "." || v == ".." || strings.HasPrefix(v, "-") ||
				i == 0 && !strings.ContainsRune(v, '/') {
				continue
			}
			if ofProject(root, dir, v, i == 0) {
				return "", acp.Coded(acp.ProblemProjectFile, "path", approvals.Printable(v),
					fmt.Errorf("the command runs %s, a file of the project, which can change after an approval: "+
						"name a program on PATH, or a file outside the project", approvals.Printable(v)))
			}
			if !filepath.IsAbs(v) {
				continue
			}
			sum, err := fileSum(v)
			if err != nil {
				return "", err
			}
			if sum != "" {
				m.Files[v] = sum
			}
		}
	}
	if len(argv) > 0 && slices.Contains(packageRunners, filepath.Base(argv[0])) {
		sum, err := fileSum(filepath.Join(dir, ".npmrc"))
		if err != nil {
			return "", err
		}
		m.Npmrc = sum
	}
	data, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func ofProject(root, dir, v string, program bool) bool {
	if !filepath.IsAbs(v) {
		if program || strings.HasPrefix(v, "./") || strings.HasPrefix(v, "../") {
			return true
		}
		for _, in := range []string{root, dir} {
			if _, err := os.Stat(filepath.Join(in, v)); err == nil {
				return true
			}
		}
		return false
	}
	real := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil {
			return r
		}
		return filepath.Clean(p)
	}
	for _, in := range []string{root, dir} {
		for _, p := range []string{filepath.Clean(v), real(v)} {
			rel, err := filepath.Rel(real(in), p)
			if err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
				return true
			}
		}
	}
	return false
}

// fileSum is the digest of the regular file at path, "" when there is none.
func fileSum(path string) (sum string, err error) {
	defer func() {
		if err != nil {
			err = acp.Coded(acp.ProblemFileUnreadable, "path", approvals.Printable(path), err)
		}
	}()
	info, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && !info.Mode().IsRegular() {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(path) // #nosec G304 -- a file the approved command names
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(data)
	return hex.EncodeToString(digest[:]), nil
}

var plainWord = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shown is argv as a person reads it: each word apart, quoted for a shell when
// it is not plain, with nothing that does not print left raw.
func shown(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		switch {
		case plainWord.MatchString(a):
			words[i] = a
		case approvals.Printable(a) == a:
			words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		default:
			words[i] = approvals.Printable(a)
		}
	}
	return strings.Join(words, " ")
}
