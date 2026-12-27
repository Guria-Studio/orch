package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Judge is the person's side of the optional judge in Settings (F32): their
// choice per project folder, their keys and addresses, and their approval.
// Bound to the window only: no HTTP route and no MCP tool reaches it. No value
// it returns holds a key. Wails logs a call's arguments only at Debug, which
// the app's logger does not print.
type Judge struct{ projects *Projects }

// JudgeState is what the section shows for one folder.
type JudgeState struct {
	// Server: the folder is on a server, where Commands set the judge up;
	// nothing is written here.
	Server bool   `json:"server"`
	Folder string `json:"folder"`
	Origin string `json:"origin"`
	// Destination and Model are the person's choice, else the project's
	// suggestion (Suggested), else "".
	Destination string `json:"destination"`
	Model       string `json:"model"`
	On          bool   `json:"on"`
	Suggested   bool   `json:"suggested"`
	// Approved: this destination, model and address are approved.
	Approved bool `json:"approved"`
	// Keys says which destinations have a key saved.
	Keys         map[string]bool         `json:"keys"`
	Destinations []judge.DestinationInfo `json:"destinations"`
}

// JudgeShown is what an approval holds for. The window gives it back as it
// showed it.
type JudgeShown struct {
	Folder      string `json:"folder"`
	Origin      string `json:"origin"`
	Destination string `json:"destination"`
	Model       string `json:"model"`
	Address     string `json:"address"`
}

// JudgeApproval is an approval's answer. Changed: what was shown is not what
// is there now, so nothing was written.
type JudgeApproval struct {
	State   JudgeState `json:"state"`
	Changed bool       `json:"changed"`
}

// judgeFolder is a folder of this Mac: its project's key in the personal
// files, and those files.
type judgeFolder struct {
	paths                   config.Paths
	key, personal, approved string
}

func emptyJudgeState() JudgeState {
	return JudgeState{Keys: map[string]bool{}, Destinations: judge.Destinations()}
}

func (s *Judge) local(root string) (f judgeFolder, err error) {
	if !slices.Contains(s.projects.folders(), root) {
		return f, fmt.Errorf("%s is not a folder of this window", approvals.Printable(root))
	}
	if f.paths, err = config.ResolvePaths(root, "", ""); err != nil {
		return f, err
	}
	if f.key, err = approvals.ProjectKey(f.paths.Root); err != nil {
		return f, err
	}
	if f.personal, err = judge.Path(); err != nil {
		return f, err
	}
	f.approved, err = approvals.Path()
	return f, err
}

// asPerson is local for a write, which only a person of this Mac makes.
func (s *Judge) asPerson(root string) (judgeFolder, error) {
	if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
		return judgeFolder{}, errors.New("this is for a person: ORCH_TASK_ID is set, so this is a task's agent")
	}
	if strings.HasPrefix(root, remotePrefix) {
		return judgeFolder{}, errors.New("this folder is on a server: set the judge up there")
	}
	return s.local(root)
}

// Read is bound: the state of root. It writes and sends nothing.
func (s *Judge) Read(ctx context.Context, root string) (JudgeState, error) {
	st := emptyJudgeState()
	if strings.HasPrefix(root, remotePrefix) {
		_, path, _, err := workspace.ParseRoot(root)
		if err != nil {
			return st, err
		}
		st.Server, st.Folder = true, approvals.Printable(path)
		return st, nil
	}
	f, err := s.local(root)
	if err != nil {
		return st, err
	}
	res, err := config.Load(f.paths.ConfigYAML, f.paths.Root)
	if err != nil {
		return st, fmt.Errorf("config: %s", approvals.Printable(err.Error()))
	}
	person, err := judge.Load(f.personal)
	if err != nil {
		return st, err
	}
	suggestion := res.Config.Verify.Judge
	_, chosen := person.Choice(f.key)
	c := person.Selected(f.key, suggestion.Destination, suggestion.Model)
	origin, err := approvals.Origin(ctx, f.key)
	if err != nil {
		return st, err
	}
	st.Folder, st.Origin = approvals.Printable(f.key), approvals.Printable(origin)
	st.Destination, st.Model, st.On = c.Destination, c.Model, c.On
	st.Suggested = !chosen && c.Destination != ""
	for i, d := range st.Destinations {
		access := person.Access(d.ID)
		st.Destinations[i].Address = access.URL
		st.Keys[d.ID] = access.Key != ""
	}
	if c.Destination != "" {
		reader := approvals.NewReader(f.approved, f.paths.Root, func(string) {})
		st.Approved = reader.Judge(ctx, c.Destination, c.Model, person.Access(c.Destination).URL)
	}
	return st, nil
}

// Commands is bound: what to run on the server of a folder that is on one, for
// this choice. Nothing is run or saved here.
func (s *Judge) Commands(root, destination, model, address string) ([]string, error) {
	commands := []string{}
	if !strings.HasPrefix(root, remotePrefix) {
		return commands, nil
	}
	_, path, _, err := workspace.ParseRoot(root)
	if err != nil {
		return commands, err
	}
	info, known := judge.Info(destination)
	// A command with a character that does not show would not be what it
	// looks like.
	if !known || approvals.Printable(path) != path {
		return commands, nil
	}
	quote := func(v string) string { return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'" }
	project := " --project-root " + quote(path)
	use := "orch judge use " + destination
	if approvals.ValidJudge(destination, model) == nil {
		use += " --model " + quote(model)
	}
	if info.Editable && judge.CheckAddress(address) == nil {
		use += " --address " + quote(address)
	}
	return []string{
		use + project,
		"orch judge key " + destination,
		"orch approve judge" + project,
		"orch judge on" + project,
		"orch judge off" + project,
	}, nil
}

// Choose is bound: saves where and with which model. Another of either leaves
// it off until it is turned on again. It approves nothing.
func (s *Judge) Choose(ctx context.Context, root, destination, model string) (JudgeState, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	now, err := s.Read(ctx, root)
	if err != nil {
		return now, err
	}
	on := now.On && destination == now.Destination && model == now.Model
	if err := judge.SetChoice(f.personal, f.key, judge.Choice{On: on, Destination: destination, Model: model}); err != nil {
		return now, err
	}
	return s.Read(ctx, root)
}

// SetOn is bound. Off keeps the choice, the key and the approval, and asks
// nothing of the project, so it works when the rest does not. On needs what is
// chosen to be approved already, with its key where one is needed.
func (s *Judge) SetOn(ctx context.Context, root string, on bool) (JudgeState, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if !on {
		person, err := judge.Load(f.personal)
		if err != nil {
			return emptyJudgeState(), err
		}
		if c, chosen := person.Choice(f.key); chosen {
			c.On = false
			if err := judge.SetChoice(f.personal, f.key, c); err != nil {
				return emptyJudgeState(), err
			}
		}
		return s.Read(ctx, root)
	}
	now, err := s.Read(ctx, root)
	if err != nil {
		return now, err
	}
	if !now.Approved || !now.ready() {
		return now, errors.New("approve it first: the judge is not ready to be turned on")
	}
	if err := judge.SetChoice(f.personal, f.key, judge.Choice{On: true, Destination: now.Destination, Model: now.Model}); err != nil {
		return now, err
	}
	return s.Read(ctx, root)
}

// ready: what is chosen has an address, and a key where one is needed.
func (st JudgeState) ready() bool {
	for _, d := range st.Destinations {
		if d.ID == st.Destination {
			return d.Address != "" && (!d.KeyRequired || st.Keys[d.ID])
		}
	}
	return false
}

// Approve is bound: approves what the window showed and turns it on, only if
// that is still what is there.
func (s *Judge) Approve(ctx context.Context, root string, shown JudgeShown) (JudgeApproval, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return JudgeApproval{State: emptyJudgeState()}, err
	}
	now, err := s.Read(ctx, root)
	if err != nil {
		return JudgeApproval{State: now}, err
	}
	person, err := judge.Load(f.personal)
	if err != nil {
		return JudgeApproval{State: now}, err
	}
	origin, err := approvals.Origin(ctx, f.key)
	if err != nil {
		return JudgeApproval{State: now}, err
	}
	address := person.Access(shown.Destination).URL
	// With nothing chosen or suggested, what was shown is the choice.
	other := now.Destination != "" && (shown.Destination != now.Destination || shown.Model != now.Model)
	if other || shown.Folder != now.Folder || shown.Origin != approvals.Printable(origin) || shown.Address != address || address == "" {
		return JudgeApproval{State: now, Changed: true}, nil
	}
	info, _ := judge.Info(shown.Destination)
	if info.KeyRequired && !now.Keys[shown.Destination] {
		return JudgeApproval{State: now}, errors.New("there is no key: add it first")
	}
	entry := approvals.Judge{Origin: origin, Model: shown.Model, URL: address}
	if err := approvals.ApproveJudge(f.approved, f.key, shown.Destination, entry, time.Now()); err != nil {
		return JudgeApproval{State: now}, err
	}
	if err := judge.SetChoice(f.personal, f.key, judge.Choice{On: true, Destination: shown.Destination, Model: shown.Model}); err != nil {
		return JudgeApproval{State: now}, err
	}
	st, err := s.Read(ctx, root)
	return JudgeApproval{State: st}, err
}

// SetKey is bound: the key goes in and never comes back.
func (s *Judge) SetKey(ctx context.Context, root, destination, key string) (JudgeState, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if err := judge.SetKey(f.personal, destination, key); err != nil {
		return emptyJudgeState(), err
	}
	return s.Read(ctx, root)
}

// RemoveKey is bound.
func (s *Judge) RemoveKey(ctx context.Context, root, destination string) (JudgeState, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if err := judge.RemoveKey(f.personal, destination); err != nil {
		return emptyJudgeState(), err
	}
	return s.Read(ctx, root)
}

// SetAddress is bound. A different address drops its key and its approvals.
func (s *Judge) SetAddress(ctx context.Context, root, destination, address string) (JudgeState, error) {
	f, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if err := judge.SetAddress(f.personal, f.approved, destination, strings.TrimSpace(address)); err != nil {
		return emptyJudgeState(), err
	}
	return s.Read(ctx, root)
}

// Test is bound: asks the built-in example. It sends nothing of the project.
func (s *Judge) Test(ctx context.Context, root, destination, model string) (judge.TestResult, error) {
	none := judge.TestResult{Answers: []judge.TestAnswer{}}
	f, err := s.asPerson(root)
	if err != nil {
		return none, err
	}
	if err := approvals.ValidJudge(destination, model); err != nil {
		return none, err
	}
	person, err := judge.Load(f.personal)
	if err != nil {
		return none, err
	}
	return judge.Test(ctx, destination, model, person.Access(destination)), nil
}
