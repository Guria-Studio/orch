package local

// The person's side of the judge for one project folder (F32), as the app's
// window does it: on this Mac directly, on a server by its daemon. The caller
// admits root first. Every write is a person's: a task's agent is refused.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// judgeFolder is root's paths and what its config suggests.
func judgeFolder(root string) (paths config.Paths, suggested config.Judge, err error) {
	if paths, err = config.ResolvePaths(root, "", ""); err != nil {
		return paths, suggested, err
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		return paths, suggested, fmt.Errorf("config: %s", approvals.Printable(err.Error()))
	}
	return paths, res.Config.Verify.Judge, nil
}

// judgeAsPerson is judgeFolder for a write.
func judgeAsPerson(root string) (config.Paths, config.Judge, error) {
	if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
		return config.Paths{}, config.Judge{}, errors.New("this is for a person: ORCH_TASK_ID is set, so this is a task's agent")
	}
	return judgeFolder(root)
}

// JudgeRead is the judge of root. It writes and sends nothing.
func JudgeRead(ctx context.Context, root string) (judge.WindowState, error) {
	st := judge.EmptyWindowState()
	paths, suggested, err := judgeFolder(root)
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

// JudgeChoose saves where and with which model. Another of either leaves it
// off until it is turned on again (judge.Use would turn it on). It approves
// nothing.
func JudgeChoose(ctx context.Context, root, destination, model string) (judge.WindowState, error) {
	paths, _, err := judgeAsPerson(root)
	if err != nil {
		return judge.EmptyWindowState(), err
	}
	now, err := JudgeRead(ctx, root)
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
	return JudgeRead(ctx, root)
}

// judgeReady: what is chosen has an address, and a key where one is needed.
func judgeReady(st judge.WindowState) bool {
	for _, d := range st.Destinations {
		if d.ID == st.Destination {
			return d.Address != "" && (!d.KeyRequired || st.Keys[d.ID])
		}
	}
	return false
}

// JudgeSetOn turns it on or off. Off keeps the choice, the key and the
// approval. On needs what is chosen to be approved already, with its key where
// one is needed.
func JudgeSetOn(ctx context.Context, root string, on bool) (judge.WindowState, error) {
	paths, suggested, err := judgeAsPerson(root)
	if err != nil {
		return judge.EmptyWindowState(), err
	}
	if on {
		now, err := JudgeRead(ctx, root)
		if err != nil {
			return now, err
		}
		if !now.Approved || !judgeReady(now) {
			return now, errors.New("approve it first: the judge is not ready to be turned on")
		}
	}
	if err := judge.SetOn(ctx, paths.Root, on, suggested.Destination, suggested.Model); err != nil {
		return judge.EmptyWindowState(), err
	}
	return JudgeRead(ctx, root)
}

// JudgeApprove approves what the window showed and turns it on, only if that
// is still what is there.
func JudgeApprove(ctx context.Context, root string, shown judge.WindowShown) (judge.WindowApproval, error) {
	answer := func(changed bool, err error) (judge.WindowApproval, error) {
		st, readErr := JudgeRead(ctx, root)
		return judge.WindowApproval{State: st, Changed: changed}, errors.Join(err, readErr)
	}
	paths, suggested, err := judgeAsPerson(root)
	if err != nil {
		return judge.WindowApproval{State: judge.EmptyWindowState()}, err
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

// JudgeRevoke removes the project's approval of every destination.
func JudgeRevoke(ctx context.Context, root string) (judge.WindowState, error) {
	paths, _, err := judgeAsPerson(root)
	if err != nil {
		return judge.EmptyWindowState(), err
	}
	if err := judge.Revoke(paths.Root); err != nil {
		return judge.EmptyWindowState(), err
	}
	return JudgeRead(ctx, root)
}

// judgeWrite runs one write of the person's files and reads the state again.
func judgeWrite(ctx context.Context, root string, do func(store string) error) (judge.WindowState, error) {
	if _, _, err := judgeAsPerson(root); err != nil {
		return judge.EmptyWindowState(), err
	}
	store, err := judge.Path()
	if err != nil {
		return judge.EmptyWindowState(), err
	}
	if err := do(store); err != nil {
		return judge.EmptyWindowState(), err
	}
	return JudgeRead(ctx, root)
}

// addressChanged words the refusal of an address that is no longer the one
// shown.
func addressChanged(err error) error {
	var changed *judge.AddressChanged
	if errors.As(err, &changed) {
		return workspace.NewCoded("judge.address_changed", changed.Error(), "address", changed.Address)
	}
	return err
}

// JudgeSetKey writes the key, which never comes back, for the address shown.
func JudgeSetKey(ctx context.Context, root, destination, key, address string) (judge.WindowState, error) {
	return judgeWrite(ctx, root, func(store string) error { return addressChanged(judge.SetKeyAt(store, destination, key, address)) })
}

// JudgeRemoveKey removes destination's key.
func JudgeRemoveKey(ctx context.Context, root, destination string) (judge.WindowState, error) {
	return judgeWrite(ctx, root, func(store string) error { return judge.RemoveKey(store, destination) })
}

// JudgeSetAddress sets an address. A different one drops its key and its
// approvals.
func JudgeSetAddress(ctx context.Context, root, destination, address string) (judge.WindowState, error) {
	return judgeWrite(ctx, root, func(store string) error {
		return judge.SetAddress(store, destination, strings.TrimSpace(address))
	})
}

// JudgeTest asks the built-in example from this machine. It sends nothing of
// the project.
func JudgeTest(ctx context.Context, root, destination, model, address string) (judge.TestResult, error) {
	none := judge.TestResult{Answers: []judge.TestAnswer{}}
	if _, _, err := judgeAsPerson(root); err != nil {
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
	// What is compared is what is asked: one read of the file.
	access := person.Access(destination)
	if access.URL != address {
		return none, addressChanged(&judge.AddressChanged{Address: approvals.Printable(access.URL)})
	}
	return judge.Test(ctx, destination, model, access), nil
}
