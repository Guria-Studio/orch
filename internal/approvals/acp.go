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
		if f.ACP == nil {
			f.ACP = map[string]map[string]ACP{}
		}
		if f.ACP[key] == nil {
			f.ACP[key] = map[string]ACP{}
		}
		f.ACP[key][agent] = e
	})
}

// RevokeACP removes the project's approval of agent.
func RevokeACP(path, key, agent string) error {
	return update(path, func(f *File) {
		delete(f.ACP[key], agent)
		if len(f.ACP[key]) == 0 {
			delete(f.ACP, key)
		}
	})
}
