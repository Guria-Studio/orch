// Package hooks is the person's own commands, run when something happens in
// a run (F30). They come from ~/.orch/hooks.yaml and nowhere else, never
// from a project, and each runs only after the person approved it as it is
// now (internal/approvals).
package hooks

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// The events a hook can name.
const (
	NeedsAttention = "needs_attention"
	AgentCut       = "agent_cut"
	TaskHandedOver = "task_handed_over"
	ServerDown     = "server_down"
	ServerBack     = "server_back"
	RunEnded       = "run_ended"
)

// Events are all of them.
var Events = []string{NeedsAttention, AgentCut, TaskHandedOver, ServerDown, ServerBack, RunEnded}

const (
	defaultTimeoutS = 30
	maxTimeoutS     = 300
)

// Hook is one command and the events that run it.
type Hook struct {
	Events []string `yaml:"events"`
	// Command is the argv, run without a shell. Command[0] is absolute.
	Command []string `yaml:"command"`
	// TimeoutS is in seconds, from 1 to 300 once loaded.
	TimeoutS int `yaml:"timeout_s"`
}

// Timeout is how long one run of the hook may take.
func (h Hook) Timeout() time.Duration { return time.Duration(h.TimeoutS) * time.Second }

// Hash is what the hook's approval is for (approvals.HookHash).
func (h Hook) Hash() (string, error) {
	return approvals.HookHash(h.Events, h.Command, h.TimeoutS)
}

// Path is ~/.orch/hooks.yaml.
func Path() (string, error) {
	dir, err := approvals.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hooks.yaml"), nil
}

// Load reads the hooks file at path: the hooks that can run, approved or not,
// and why anything was left out. No file is no hooks and no warning. A file
// that is not the person's alone to write, or does not parse, gives no hooks
// and one warning. The warnings are safe to print.
func Load(path string) ([]Hook, []string) {
	ignored := func(err error) ([]Hook, []string) {
		return nil, []string{"the hooks file is ignored: " + err.Error()}
	}
	data, err := approvals.ReadPrivate(path, 0o022)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return ignored(err)
	}

	var file struct {
		Hooks []Hook `yaml:"hooks"`
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	err = dec.Decode(&file)
	if err == nil {
		var more yaml.Node
		if err = dec.Decode(&more); err == nil {
			err = errors.New("it holds more than one document")
		}
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return ignored(fmt.Errorf("%s does not parse: %s",
			approvals.Printable(path), approvals.Printable(strings.ReplaceAll(err.Error(), "\n", " "))))
	}

	var hooks []Hook
	var warnings []string
	for i, h := range file.Hooks {
		unknown := slices.IndexFunc(h.Events, func(e string) bool { return !slices.Contains(Events, e) })
		var why string
		switch {
		case len(h.Command) == 0 || !filepath.IsAbs(h.Command[0]):
			why = "command must start with an absolute path"
		case len(h.Events) == 0:
			why = "it names no event"
		case unknown >= 0:
			why = fmt.Sprintf("unknown event %q", h.Events[unknown])
		}
		if why != "" {
			warnings = append(warnings, fmt.Sprintf("hook %d of %s is skipped: %s", i+1, approvals.Printable(path), why))
			continue
		}
		if h.TimeoutS <= 0 {
			h.TimeoutS = defaultTimeoutS
		}
		h.TimeoutS = min(h.TimeoutS, maxTimeoutS)
		hooks = append(hooks, h)
	}
	return hooks, warnings
}
