package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/approvals"
)

// The person's approval, from the window, of an ACP agent for a folder of this
// Mac (internal/acpgate). What there is to approve comes from the project's
// GET /api/claude-permissions; only this and `orch approve acp` write it.

// ACPAnswer is an approval's. Changed: what was shown is not what is there
// now, so nothing was written.
type ACPAnswer struct {
	Agent   acpgate.Agent `json:"agent"`
	Changed bool          `json:"changed"`
}

// ApproveACP is bound: approves the agent for root only if it is still what
// the window showed, which pin names.
func (s *Personal) ApproveACP(ctx context.Context, root, agent, pin string) (ACPAnswer, error) {
	if err := s.acpPerson(ctx, root, agent); err != nil {
		return ACPAnswer{}, err
	}
	now, err := acpgate.Inspect(ctx, root, root, "", agent)
	if err != nil {
		return ACPAnswer{}, err
	}
	if now.Problem != "" {
		return ACPAnswer{Agent: now}, errors.New(now.Problem)
	}
	if now.Pin != pin {
		return ACPAnswer{Agent: now, Changed: true}, nil
	}
	if err := acpgate.Approve(ctx, root, agent, pin); err != nil {
		return ACPAnswer{Agent: now}, err
	}
	now, err = acpgate.Inspect(ctx, root, root, "", agent)
	return ACPAnswer{Agent: now}, err
}

// RevokeACP is bound: takes the agent's approval of root back.
func (s *Personal) RevokeACP(ctx context.Context, root, agent string) (ACPAnswer, error) {
	if err := s.acpPerson(ctx, root, agent); err != nil {
		return ACPAnswer{}, err
	}
	if err := acpgate.Revoke(root, agent); err != nil {
		return ACPAnswer{}, err
	}
	now, err := acpgate.Inspect(ctx, root, root, "", agent)
	return ACPAnswer{Agent: now}, err
}

// LeaveACP is bound: the person leaves these agents unapproved in root.
func (s *Personal) LeaveACP(ctx context.Context, root string, agents []string) error {
	// Any id can be left: leaving only holds, and a run waits for it.
	if strings.HasPrefix(root, remotePrefix) {
		return errors.New("this folder is on a server: run `orch approve acp <agent> --leave` there")
	}
	if _, err := s.asPerson(ctx, root); err != nil {
		return err
	}
	return acpgate.Leave(ctx, root, "", agents)
}

// acpPerson refuses what only a person of this Mac does, on a folder of it.
func (s *Personal) acpPerson(ctx context.Context, root, agent string) error {
	if err := approvals.ValidACP(agent); err != nil {
		return err
	}
	if strings.HasPrefix(root, remotePrefix) {
		return fmt.Errorf("this folder is on a server: run `orch approve acp %s` there", agent)
	}
	_, err := s.asPerson(ctx, root)
	return err
}
