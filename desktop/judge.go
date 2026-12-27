package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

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

func emptyJudgeState() JudgeState {
	return JudgeState{Keys: map[string]bool{}, Destinations: judge.Destinations()}
}

// local is root as a folder of this Mac, with what its config suggests.
func (s *Judge) local(root string) (paths config.Paths, suggested config.Judge, err error) {
	if !slices.Contains(s.projects.folders(), root) {
		return paths, suggested, fmt.Errorf("%s is not a folder of this window", approvals.Printable(root))
	}
	if paths, err = config.ResolvePaths(root, "", ""); err != nil {
		return paths, suggested, err
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return paths, suggested, fmt.Errorf("config: %s", approvals.Printable(err.Error()))
	}
	return paths, res.Config.Verify.Judge, nil
}

// asPerson is local for a write, which only a person of this Mac makes.
func (s *Judge) asPerson(root string) (config.Paths, config.Judge, error) {
	switch _, inTask := os.LookupEnv("ORCH_TASK_ID"); {
	case inTask:
		return config.Paths{}, config.Judge{}, errors.New("this is for a person: ORCH_TASK_ID is set, so this is a task's agent")
	case onServer(root):
		return config.Paths{}, config.Judge{}, errors.New("this folder is on a server: set the judge up there")
	}
	return s.local(root)
}

// onServer: root's judge belongs to a server. The window writes nothing there.
func onServer(root string) bool { return strings.HasPrefix(root, remotePrefix) }

// Read is bound: the state of root. It writes and sends nothing.
func (s *Judge) Read(ctx context.Context, root string) (JudgeState, error) {
	st := emptyJudgeState()
	if onServer(root) {
		_, path, _, err := workspace.ParseRoot(root)
		if err != nil {
			return st, err
		}
		st.Server, st.Folder = true, approvals.Printable(path)
		return st, nil
	}
	paths, suggested, err := s.local(root)
	if err != nil {
		return st, err
	}
	now, err := judge.Resolve(ctx, paths.Root, suggested.Destination, suggested.Model)
	if err != nil {
		return st, err
	}
	store, err := judge.Path()
	if err != nil {
		return st, err
	}
	person, err := judge.Load(store)
	if err != nil {
		return st, err
	}
	st.Folder, st.Origin = approvals.Printable(now.Folder), approvals.Printable(now.Origin)
	st.Destination, st.Model, st.On = now.Choice.Destination, now.Choice.Model, now.Choice.On
	st.Suggested = !now.Chosen && now.Choice.Destination != ""
	st.Approved = now.Approved
	for i, d := range st.Destinations {
		access := person.Access(d.ID)
		st.Destinations[i].Address = access.URL
		st.Keys[d.ID] = access.Key != ""
	}
	return st, nil
}

// Commands is bound: what to run on the server of a folder that is on one, for
// this choice. Nothing is run or saved here.
func (s *Judge) Commands(root, destination, model, address string) ([]string, error) {
	commands := []string{}
	if !onServer(root) {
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
// it off until it is turned on again (judge.Use would turn it on). It approves
// nothing.
func (s *Judge) Choose(ctx context.Context, root, destination, model string) (JudgeState, error) {
	if _, _, err := s.asPerson(root); err != nil {
		return emptyJudgeState(), err
	}
	now, err := s.Read(ctx, root)
	if err != nil {
		return now, err
	}
	paths, _, err := s.local(root)
	if err != nil {
		return now, err
	}
	store, err := judge.Path()
	if err != nil {
		return now, err
	}
	key, err := approvals.ProjectKey(paths.Root)
	if err != nil {
		return now, err
	}
	on := now.On && destination == now.Destination && model == now.Model
	if err := judge.SetChoice(store, key, judge.Choice{On: on, Destination: destination, Model: model}); err != nil {
		return now, err
	}
	return s.Read(ctx, root)
}

// SetOn is bound. Off keeps the choice, the key and the approval. On needs what
// is chosen to be approved already, with its key where one is needed.
func (s *Judge) SetOn(ctx context.Context, root string, on bool) (JudgeState, error) {
	paths, suggested, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if on {
		now, err := s.Read(ctx, root)
		if err != nil {
			return now, err
		}
		if !now.Approved || !now.ready() {
			return now, errors.New("approve it first: the judge is not ready to be turned on")
		}
	}
	if err := judge.SetOn(ctx, paths.Root, on, suggested.Destination, suggested.Model); err != nil {
		return emptyJudgeState(), err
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
	answer := func(changed bool, err error) (JudgeApproval, error) {
		st, readErr := s.Read(ctx, root)
		return JudgeApproval{State: st, Changed: changed}, errors.Join(err, readErr)
	}
	paths, suggested, err := s.asPerson(root)
	if err != nil {
		return JudgeApproval{State: emptyJudgeState()}, err
	}
	now, err := judge.Resolve(ctx, paths.Root, suggested.Destination, suggested.Model)
	if err != nil {
		return answer(false, err)
	}
	// With nothing chosen or suggested, what was shown is the choice.
	if now.Choice.Destination == "" {
		if now, err = judge.Resolve(ctx, paths.Root, shown.Destination, shown.Model); err != nil {
			return answer(false, err)
		}
	}
	if shown.Destination != now.Choice.Destination || shown.Model != now.Choice.Model || shown.Address != now.Access.URL ||
		shown.Folder != approvals.Printable(now.Folder) || shown.Origin != approvals.Printable(now.Origin) {
		return answer(true, nil)
	}
	if info, _ := judge.Info(shown.Destination); info.KeyRequired && now.Access.Key == "" {
		return answer(false, errors.New("there is no key: add it first"))
	}
	return answer(false, judge.Approve(now))
}

// Revoke is bound: removes the project's approval of every destination.
func (s *Judge) Revoke(ctx context.Context, root string) (JudgeState, error) {
	paths, _, err := s.asPerson(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	if err := judge.Revoke(paths.Root); err != nil {
		return emptyJudgeState(), err
	}
	return s.Read(ctx, root)
}

// write runs one write of the person's files and reads the state again.
func (s *Judge) write(ctx context.Context, root string, do func(store string) error) (JudgeState, error) {
	if _, _, err := s.asPerson(root); err != nil {
		return emptyJudgeState(), err
	}
	store, err := judge.Path()
	if err != nil {
		return emptyJudgeState(), err
	}
	if err := do(store); err != nil {
		return emptyJudgeState(), err
	}
	return s.Read(ctx, root)
}

// SetKey is bound: the key goes in and never comes back.
func (s *Judge) SetKey(ctx context.Context, root, destination, key string) (JudgeState, error) {
	return s.write(ctx, root, func(store string) error { return judge.SetKey(store, destination, key) })
}

// RemoveKey is bound.
func (s *Judge) RemoveKey(ctx context.Context, root, destination string) (JudgeState, error) {
	return s.write(ctx, root, func(store string) error { return judge.RemoveKey(store, destination) })
}

// SetAddress is bound. A different address drops its key and its approvals.
func (s *Judge) SetAddress(ctx context.Context, root, destination, address string) (JudgeState, error) {
	return s.write(ctx, root, func(store string) error {
		approved, err := approvals.Path()
		if err != nil {
			return err
		}
		return judge.SetAddress(store, approved, destination, strings.TrimSpace(address))
	})
}

// Test is bound: asks the built-in example. It sends nothing of the project.
func (s *Judge) Test(ctx context.Context, root, destination, model string) (judge.TestResult, error) {
	none := judge.TestResult{Answers: []judge.TestAnswer{}}
	if _, _, err := s.asPerson(root); err != nil {
		return none, err
	}
	if err := approvals.ValidJudge(destination, model); err != nil {
		return none, err
	}
	store, err := judge.Path()
	if err != nil {
		return none, err
	}
	person, err := judge.Load(store)
	if err != nil {
		return none, err
	}
	return judge.Test(ctx, destination, model, person.Access(destination)), nil
}
