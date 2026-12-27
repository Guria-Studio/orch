package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Judge is the person's side of the optional judge in Settings (F32): their
// choice per project folder, their keys and addresses, and their approval.
// Bound to the window only: no HTTP route and no MCP tool reaches it. No value
// it returns holds a key. Wails logs a call's arguments only at Debug, which
// the app's logger does not print.
type Judge struct {
	projects *Projects
	servers  *Servers
}

// JudgeState is what the section shows for one folder.
type JudgeState struct {
	// Server: the folder is on a server: every other field is the server's,
	// and nothing is written on this Mac.
	Server bool `json:"server"`
	// Supported is false only for a server whose orch is too old: the window
	// then shows the commands to run there.
	Supported bool   `json:"supported"`
	Folder    string `json:"folder"`
	Origin    string `json:"origin"`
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

func emptyJudgeState() JudgeState { return JudgeState(judge.EmptyWindowState()) }

// local is root as a folder of this Mac, one of this window's.
func (s *Judge) local(root string) error {
	if !slices.Contains(s.projects.folders(), root) {
		return fmt.Errorf("%s is not a folder of this window", approvals.Printable(root))
	}
	return nil
}

// asPerson is local for a write, which only a person of this Mac makes.
func (s *Judge) asPerson(root string) error {
	if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
		return errors.New("this is for a person: ORCH_TASK_ID is set, so this is a task's agent")
	}
	if onServer(root) {
		return nil
	}
	return s.local(root)
}

// onServer: root's judge belongs to a server, whose daemon reads and writes it.
func onServer(root string) bool { return strings.HasPrefix(root, remotePrefix) }

// judgeHost is a server's part of the judge (internal/workspace/remote).
type judgeHost interface {
	JudgeRead(ctx context.Context, root string) (judge.WindowState, error)
	JudgeChoose(ctx context.Context, root, destination, model string) (judge.WindowState, error)
	JudgeSetOn(ctx context.Context, root string, on bool) (judge.WindowState, error)
	JudgeApprove(ctx context.Context, root string, shown judge.WindowShown) (judge.WindowApproval, error)
	JudgeRevoke(ctx context.Context, root string) (judge.WindowState, error)
	JudgeSetKey(ctx context.Context, root, destination, key, address string) (judge.WindowState, error)
	JudgeRemoveKey(ctx context.Context, root, destination string) (judge.WindowState, error)
	JudgeSetAddress(ctx context.Context, root, destination, address string) (judge.WindowState, error)
	JudgeTest(ctx context.Context, root, destination, model, address string) (judge.TestResult, error)
}

// server is the part that serves root, a folder on a server, and its path.
func (s *Judge) server(root string) (judgeHost, string, error) {
	h, path, _, err := newRouter(nil, s.servers).folder(root)
	if err != nil {
		return nil, "", err
	}
	host, ok := h.(judgeHost)
	if !ok {
		return nil, "", badTarget(root)
	}
	return host, path, nil
}

// there runs one call of a server folder's part and marks its state.
func (s *Judge) there(root string, call func(judgeHost, string) (judge.WindowState, error)) (JudgeState, error) {
	host, path, err := s.server(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	got, err := call(host, path)
	if err != nil {
		return emptyJudgeState(), err
	}
	return fromServer(got), nil
}

func fromServer(st judge.WindowState) JudgeState {
	st.Server, st.Supported = true, true
	return JudgeState(st)
}

// state runs one write on this Mac or on root's server.
func (s *Judge) state(root string, here func() (judge.WindowState, error), there func(judgeHost, string) (judge.WindowState, error)) (JudgeState, error) {
	if err := s.asPerson(root); err != nil {
		return emptyJudgeState(), err
	}
	if onServer(root) {
		return s.there(root, there)
	}
	st, err := here()
	return JudgeState(st), err
}

// Read is bound: the state of root. It writes and sends nothing.
func (s *Judge) Read(ctx context.Context, root string) (JudgeState, error) {
	if !onServer(root) {
		if err := s.local(root); err != nil {
			return emptyJudgeState(), err
		}
		st, err := local.JudgeRead(ctx, root)
		return JudgeState(st), err
	}
	if s.servers != nil {
		st, err := s.there(root, func(h judgeHost, path string) (judge.WindowState, error) { return h.JudgeRead(ctx, path) })
		if code, _ := codeOf(err); code != "judge.server_unsupported" {
			return st, err
		}
	}
	// A server's part from before the judge's methods: its commands only.
	_, path, _, err := workspace.ParseRoot(root)
	if err != nil {
		return emptyJudgeState(), err
	}
	return JudgeState(judge.OlderServerWindowState(approvals.Printable(path))), nil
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
// it off until it is turned on again. It approves nothing.
func (s *Judge) Choose(ctx context.Context, root, destination, model string) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeChoose(ctx, root, destination, model) },
		func(h judgeHost, path string) (judge.WindowState, error) {
			return h.JudgeChoose(ctx, path, destination, model)
		})
}

// SetOn is bound. Off keeps the choice, the key and the approval. On needs what
// is chosen to be approved already, with its key where one is needed.
func (s *Judge) SetOn(ctx context.Context, root string, on bool) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeSetOn(ctx, root, on) },
		func(h judgeHost, path string) (judge.WindowState, error) { return h.JudgeSetOn(ctx, path, on) })
}

// Approve is bound: approves what the window showed and turns it on, only if
// that is still what is there.
func (s *Judge) Approve(ctx context.Context, root string, shown JudgeShown) (JudgeApproval, error) {
	none := JudgeApproval{State: emptyJudgeState()}
	if err := s.asPerson(root); err != nil {
		return none, err
	}
	if !onServer(root) {
		got, err := local.JudgeApprove(ctx, root, judge.WindowShown(shown))
		return JudgeApproval{State: JudgeState(got.State), Changed: got.Changed}, err
	}
	host, path, err := s.server(root)
	if err != nil {
		return none, err
	}
	got, err := host.JudgeApprove(ctx, path, judge.WindowShown(shown))
	if err != nil {
		return none, err
	}
	return JudgeApproval{State: fromServer(got.State), Changed: got.Changed}, nil
}

// Revoke is bound: removes the project's approval of every destination.
func (s *Judge) Revoke(ctx context.Context, root string) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeRevoke(ctx, root) },
		func(h judgeHost, path string) (judge.WindowState, error) { return h.JudgeRevoke(ctx, path) })
}

// SetKey is bound: the key goes in and never comes back. address is the one
// shown beside the field: another one there now, and it is not saved.
func (s *Judge) SetKey(ctx context.Context, root, destination, key, address string) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeSetKey(ctx, root, destination, key, address) },
		func(h judgeHost, path string) (judge.WindowState, error) {
			return h.JudgeSetKey(ctx, path, destination, key, address)
		})
}

// RemoveKey is bound.
func (s *Judge) RemoveKey(ctx context.Context, root, destination string) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeRemoveKey(ctx, root, destination) },
		func(h judgeHost, path string) (judge.WindowState, error) {
			return h.JudgeRemoveKey(ctx, path, destination)
		})
}

// SetAddress is bound. A different address drops its key and its approvals.
func (s *Judge) SetAddress(ctx context.Context, root, destination, address string) (JudgeState, error) {
	return s.state(root,
		func() (judge.WindowState, error) { return local.JudgeSetAddress(ctx, root, destination, address) },
		func(h judgeHost, path string) (judge.WindowState, error) {
			return h.JudgeSetAddress(ctx, path, destination, address)
		})
}

// Test is bound: asks the built-in example, from the machine that holds the
// folder, at the address shown. It sends nothing of the project.
func (s *Judge) Test(ctx context.Context, root, destination, model, address string) (judge.TestResult, error) {
	none := judge.TestResult{Answers: []judge.TestAnswer{}}
	if err := s.asPerson(root); err != nil {
		return none, err
	}
	if !onServer(root) {
		return local.JudgeTest(ctx, root, destination, model, address)
	}
	host, path, err := s.server(root)
	if err != nil {
		return none, err
	}
	got, err := host.JudgeTest(ctx, path, destination, model, address)
	if err != nil {
		return none, err
	}
	return got, nil
}
