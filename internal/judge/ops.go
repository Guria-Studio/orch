package judge

// The writes of the person's judge, as plain functions on this machine's files,
// for the CLI and for the app's component. None asks anything: whoever calls
// showed the person what they agree to.

import (
	"context"
	"errors"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Use saves the person's choice for the project at root and turns it on. model
// "" is the destination's first; address "" keeps the one there is.
func Use(ctx context.Context, root, destination, model, address string) error {
	if model == "" {
		model = DefaultModel(destination)
	}
	if err := approvals.ValidJudge(destination, model); err != nil {
		return err
	}
	c, err := Resolve(ctx, root, destination, model)
	if err != nil {
		return err
	}
	store, err := Path()
	if err != nil {
		return err
	}
	if address != "" {
		approved, err := approvalsPath()
		if err != nil {
			return err
		}
		if err := SetAddress(store, approved, destination, address); err != nil {
			return err
		}
	}
	return SetChoice(store, c.Folder, Choice{On: true, Destination: destination, Model: model})
}

// SetOn turns the judge on or off for the project at root; its config suggests
// destination and model for a person who has not chosen.
func SetOn(ctx context.Context, root string, on bool, destination, model string) error {
	c, err := Resolve(ctx, root, destination, model)
	if err != nil {
		return err
	}
	if c.Choice.Destination == "" {
		return errNothingChosen
	}
	store, err := Path()
	if err != nil {
		return err
	}
	c.Choice.On = on
	return SetChoice(store, c.Folder, c.Choice)
}

var errNothingChosen = errors.New("no judge is chosen for this project: orch judge use <destination>")

// Approve approves what c, from Resolve, shows (its destination, model, address
// and the project's origin) and turns it on.
func Approve(c Current) error {
	switch {
	case c.Choice.Destination == "":
		return errNothingChosen
	case c.Access.URL == "":
		return errors.New("that destination has no address yet: orch judge use " + c.Choice.Destination + " --address URL")
	}
	store, err := Path()
	if err != nil {
		return err
	}
	approved, err := approvalsPath()
	if err != nil {
		return err
	}
	if err := approvals.ApproveJudge(approved, c.Folder, c.Choice.Destination,
		approvals.Judge{Origin: c.Origin, Model: c.Choice.Model, URL: c.Access.URL}, time.Now()); err != nil {
		return err
	}
	c.Choice.On = true
	return SetChoice(store, c.Folder, c.Choice)
}

// Revoke removes the project's approval of every destination.
func Revoke(root string) error {
	if _, err := Path(); err != nil {
		return err
	}
	approved, err := approvalsPath()
	if err != nil {
		return err
	}
	folder, err := approvals.ProjectKey(root)
	if err != nil {
		return err
	}
	return approvals.RevokeJudge(approved, folder, "")
}
