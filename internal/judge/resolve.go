package judge

import (
	"context"
	"errors"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Current is the judge as it stands for one project folder on this machine.
type Current struct {
	// Folder is the approvals.ProjectKey; Origin its git origin, "" for none.
	Folder, Origin string
	// Choice is the person's, else the project's suggestion with On false;
	// Chosen says which.
	Choice Choice
	Chosen bool
	Access Access
	// Approved: the choice's destination, model and address are approved.
	Approved bool
	// own is the limits of the person's file.
	own Limits
}

// Resolve reads the personal files for the project at root, whose config
// suggests destination and model. It writes and sends nothing.
func Resolve(ctx context.Context, root, destination, model string) (Current, error) {
	var c Current
	store, err := Path()
	if errors.Is(err, errNoTestStore) {
		return Current{}, nil // under go test with no folder given: off
	}
	if err != nil {
		return c, err
	}
	approved, err := approvalsPath()
	if err != nil {
		return c, err
	}
	if c.Folder, err = approvals.ProjectKey(root); err != nil {
		return c, err
	}
	// A project must not hold the file that says what its code is sent to.
	if err := approvals.Outside(store, c.Folder); err != nil {
		return c, err
	}
	p, err := Load(store)
	if err != nil {
		return c, err
	}
	_, c.Chosen = p.Choice(c.Folder)
	c.Choice = p.Selected(c.Folder, destination, model)
	c.Access = p.Access(c.Choice.Destination)
	c.own = p.limits()
	if c.Origin, err = approvals.Origin(ctx, c.Folder); err != nil {
		return c, err
	}
	if err := approvals.Outside(approved, c.Folder); err != nil {
		return c, err
	}
	f, err := approvals.Load(approved)
	if err != nil {
		return c, err
	}
	c.Approved = f.JudgeApproved(c.Folder, c.Origin, c.Choice.Destination, c.Choice.Model, c.Access.URL)
	return c, nil
}
