package acp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"sync"
)

// RunOptions is one unattended prompt turn on an agent.
type RunOptions struct {
	Argv   []string // the agent's command
	Dir    string   // its working directory, the task's worktree
	Env    []string // its environment; nil inherits
	Model  string   // the model option's value; "" keeps the agent's default
	Effort string   // the thought_level option's value; "" keeps the default
	Prompt string
	MCP    []MCPServer
	Out    io.Writer // the JSONL transcript (Event lines)
	Stderr io.Writer // the agent's stderr and orch's warnings
	Client string    // clientInfo name and version
	Ver    string
	// RunnerDir is StartOptions.RunnerDir.
	RunnerDir string
}

// Result is the last line of a transcript: how the turn ended.
type Result struct {
	Type         string  `json:"type"` // "orch_acp_result"
	Agent        string  `json:"agent"`
	AgentVersion string  `json:"agent_version"`
	SessionID    string  `json:"session_id"`
	StopReason   string  `json:"stop_reason"`
	Text         string  `json:"text"`
	Cost         float64 `json:"cost"`
	Currency     string  `json:"currency"`
	Error        string  `json:"error,omitempty"`
}

// ResultType marks a transcript's result line.
const ResultType = "orch_acp_result"

// Run runs one prompt turn, answering every permission request with
// AllowOnce (nobody is there to ask), and writes each session update to Out
// as {"type":"session_update","update":…} before the Result line. A failure
// before the turn ends is in Result.Error.
func Run(ctx context.Context, o RunOptions) Result {
	res := Result{Type: ResultType}
	var mu sync.Mutex
	var text strings.Builder
	emit := func(v any) {
		b, _ := json.Marshal(v)
		mu.Lock()
		defer mu.Unlock()
		_, _ = o.Out.Write(append(b, '\n'))
	}
	finish := func(err error) Result {
		// A late update can still write the cost: read res under the lock.
		mu.Lock()
		if err != nil {
			res.Error = err.Error()
		}
		res.Text = text.String()
		final := res
		mu.Unlock()
		emit(final)
		return final
	}

	c, err := Start(ctx, StartOptions{Argv: o.Argv, Dir: o.Dir, Env: o.Env, Stderr: o.Stderr, SameGroup: true, RunnerDir: o.RunnerDir})
	if err != nil {
		return finish(err)
	}
	defer func() { _ = c.Close() }()
	c.OnPermission(AllowOnce)
	c.OnUpdate(func(raw json.RawMessage) {
		emit(map[string]any{"type": "session_update", "update": raw})
		var u Update
		if json.Unmarshal(raw, &u) != nil {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		text.WriteString(u.Text())
		if u.Update.Cost != nil {
			res.Cost, res.Currency = u.Update.Cost.Amount, u.Update.Cost.Currency
		}
	})

	info, err := c.Initialize(ctx, o.Client, o.Ver)
	if err != nil {
		return finish(err)
	}
	mu.Lock()
	res.Agent, res.AgentVersion = info.AgentInfo.Name, info.AgentInfo.Version
	mu.Unlock()
	s, err := c.NewSession(ctx, o.Dir, o.MCP)
	if err != nil {
		return finish(err)
	}
	mu.Lock()
	res.SessionID = s.ID
	mu.Unlock()
	if o.Model != "" {
		opts, err := c.SetOption(ctx, s, "model", o.Model)
		if err != nil {
			return finish(err)
		}
		if opts != nil {
			s.ConfigOptions = opts // the effort levels follow the model
		}
	}
	if o.Effort != "" {
		// An effort the agent does not take is the route's, not the task's,
		// fault: say so and run at the agent's default.
		if _, err := c.SetOption(ctx, s, "thought_level", o.Effort); err != nil && o.Stderr != nil {
			_, _ = fmt.Fprintf(o.Stderr, "orch acp: effort %q not applied: %v\n", o.Effort, err)
		}
	}
	stop, err := c.Prompt(ctx, s.ID, o.Prompt)
	mu.Lock()
	res.StopReason = stop
	mu.Unlock()
	return finish(err)
}
