package approvals

import (
	"fmt"
	"regexp"
	"time"
)

// ACP is what one ACP agent may run as in one project: Pin is the digest of
// the command and of what it was resolved from (internal/acpgate).
type ACP struct {
	Origin  string `json:"origin"`
	Command string `json:"command"`
	Pin     string `json:"pin"`
	At      string `json:"at"`
}

var acpAgentID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)

// ValidACP refuses an agent id that could not be shown as it is, or typed
// back in the command that approves it.
func ValidACP(agent string) error {
	if !acpAgentID.MatchString(agent) {
		return fmt.Errorf("%s is not an ACP agent id (letters, digits, dot, dash, underscore)", Printable(agent))
	}
	return nil
}

// ACPSentence is what the person approves. command is as shown to them.
func ACPSentence(agent, command string) string {
	return fmt.Sprintf("Let %s, run with `%s`, work on this project. It connects through ACP: "+
		"orch allows everything it asks for, including what you refused for claude.", Printable(agent), command)
}

// ACPApproved reports whether exactly this is approved for the agent.
func (f File) ACPApproved(key, origin, agent, pin string) bool {
	e, ok := f.ACP[key][agent]
	return ok && pin != "" && e.Origin == origin && e.Pin == pin
}

// ACPAnsweredIn reports whether the person has decided on an ACP agent in the
// project: the agents nobody approved are then held there.
func (f File) ACPAnsweredIn(key string) bool { return f.ACPDecided[key] != "" || len(f.ACP[key]) > 0 }

// ACPLeftOut reports whether the person left exactly this unapproved. pin ""
// is a command that cannot be pinned: left by the agent's id until it can.
func (f File) ACPLeftOut(key, origin, agent, pin string) bool {
	e, ok := f.ACPLeft[key][agent]
	return ok && e.Pin == pin && (pin == "" || e.Origin == origin)
}

// ApproveACP writes the approval of the agent for the project with this
// ProjectKey. e.At is set from at.
func ApproveACP(path, key, agent string, e ACP, at time.Time) error {
	if err := ValidACP(agent); err != nil {
		return err
	}
	if err := Outside(path, key); err != nil {
		return err
	}
	e.At = at.UTC().Format(time.RFC3339)
	return update(path, func(f *File) {
		drop(f.ACPLeft, key, agent)
		put(&f.ACP, key, agent, e)
		f.decided(key, e.At)
	})
}

// RevokeACP removes the project's approval of agent.
func RevokeACP(path, key, agent string, at time.Time) error {
	return update(path, func(f *File) {
		drop(f.ACP, key, agent)
		f.decided(key, at.UTC().Format(time.RFC3339))
	})
}

// LeaveACP records that the person leaves these agents unapproved, each with
// the command it has now, all in one write. It takes any id: leaving only
// holds, and must always be possible.
func LeaveACP(path, key string, agents map[string]ACP, at time.Time) error {
	if len(agents) == 0 {
		return nil
	}
	if err := Outside(path, key); err != nil {
		return err
	}
	when := at.UTC().Format(time.RFC3339)
	return update(path, func(f *File) {
		for agent, e := range agents {
			e.At = when
			drop(f.ACP, key, agent)
			put(&f.ACPLeft, key, agent, e)
		}
		f.decided(key, when)
	})
}

func (f *File) decided(key, at string) {
	if f.ACPDecided == nil {
		f.ACPDecided = map[string]string{}
	}
	f.ACPDecided[key] = at
}

func put(m *map[string]map[string]ACP, key, agent string, e ACP) {
	if *m == nil {
		*m = map[string]map[string]ACP{}
	}
	if (*m)[key] == nil {
		(*m)[key] = map[string]ACP{}
	}
	(*m)[key][agent] = e
}

func drop(m map[string]map[string]ACP, key, agent string) {
	delete(m[key], agent)
	if len(m[key]) == 0 {
		delete(m, key)
	}
}
