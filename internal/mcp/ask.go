package mcp

import (
	"context"
	"errors"
	"strings"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/project"
)

type askIn struct {
	TaskID   string   `json:"task_id" jsonschema:"the task's id, e.g. F1.T3"`
	Question string   `json:"question" jsonschema:"the one decision you need from the operator, answerable without reading your session. Never a secret: the answer is kept in the task's notes and sent to the model"`
	Options  []string `json:"options,omitempty" jsonschema:"the answers you would accept, if there are a few; the operator can also answer in their own words"`
	Author   string   `json:"author,omitempty" jsonschema:"who is asking; defaults to orch. Agents pass their model name."`
}

type askOut struct {
	OK      bool   `json:"ok"`
	TaskID  string `json:"task_id"`
	Message string `json:"message"`
}

// ask is orch_ask: block the task on a question for the operator. The answer
// reaches the task's next attempt as an operator note.
func (s *server) ask(ctx context.Context, _ *mcpsdk.CallToolRequest, in askIn) (*mcpsdk.CallToolResult, askOut, error) {
	out := askOut{TaskID: in.TaskID}
	refuse := func(msg string) (*mcpsdk.CallToolResult, askOut, error) {
		out.Message = msg
		return &mcpsdk.CallToolResult{IsError: true, Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: msg}}}, out, nil
	}
	switch {
	case strings.TrimSpace(in.TaskID) == "":
		return refuse("task_id is required")
	case strings.TrimSpace(in.Question) == "":
		return refuse("question is required: ask the one decision you need")
	}
	if _, err := s.currentStatus(ctx, in.TaskID); err != nil {
		return refuse(err.Error())
	}
	author := in.Author
	if author == "" {
		author = defaultAuthor
	}
	if err := project.Ask(ctx, s.opts.Project.Backend, in.TaskID, in.Question, in.Options, author); err != nil {
		if errors.Is(err, project.ErrIllegalTransition) {
			return refuse(in.TaskID + " cannot be blocked from its current status: " + err.Error())
		}
		return refuse(err.Error())
	}
	out.OK = true
	out.Message = in.TaskID + " is blocked until the operator answers. Commit what you have, then STOP: " +
		"the answer reaches the task's next attempt, under \"Operator notes\"."
	return nil, out, nil
}
