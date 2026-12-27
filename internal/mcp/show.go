package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
)

// orch_show (docs/arch/004-generative-ui.md, C2) draws a component in the
// desktop chat that started this server. It is registered only when that
// chat handed over its bridge (Options.Show), so `orch run` agents and a
// `.mcp.json` client never see it. Orch-native components (tasks) take a
// selector and resolve their figures here, from the project's state; the
// agent never supplies them. The resolved component goes over the bridge,
// and the tool answers with the same data as text.

// showComponents are the components this server draws.
var showComponents = []string{show.Tasks, show.Options, show.Estimate, show.Spend, show.Chart, show.Table, show.Permissions}

const showDescription = "Draw a component in the operator's desktop chat, instead of writing " +
	"it as text. component \"tasks\" shows the project's tasks as a table the operator can " +
	"open — use it for \"how is the project going?\", \"what is blocked?\", \"what is ready?\"; " +
	"give a filter (status, ids, milestone, ready) as orch_list_tasks takes it, never rows: " +
	"the tasks, their statuses and every number come from orch's own state. component " +
	"\"options\" puts a decision to the operator as buttons — a question and 2 to 8 short " +
	"choices — and waits (up to 10 minutes) for the click; the result names the choice. " +
	"component \"estimate\" shows what the next run would dispatch, cost and take, with a Run " +
	"button the operator confirms in the run panel — use it for \"what will the next run cost?\"; " +
	"give only (a task-id glob, as orch run --only) and max_tasks if the question narrows the run, " +
	"never figures: they are orch estimate's. component \"spend\" charts what the project spent " +
	"per provider and UTC day — use it for \"what have we spent?\"; give days (1 to 90, default 14). " +
	"component \"chart\" (kind bar or line, labels, 1 to 8 series of {name, values} with one number per " +
	"label, at most 366 labels) and component \"table\" (1 to 12 columns, at most 200 rows of text cells, " +
	"one per column, each at most 500 characters) draw figures YOU supply, under a visible \"Data from " +
	"the agent\" mark — use them only for data orch does not hold (test results, benchmark numbers, a " +
	"comparison you computed), never for the project's tasks, estimate or spend, which tasks, estimate and " +
	"spend read from orch. component \"permissions\" shows what claude agents are missing or were refused, " +
	"with a button only the operator can press — use it when a task was refused a tool; give task to show one task's. " +
	"Every string is shown as plain text. " +
	"The tool's result is the same data as text."

func (s *server) registerShow(srv *mcpsdk.Server) {
	mcpsdk.AddTool(srv, &mcpsdk.Tool{
		Name:        "orch_show",
		Description: showDescription,
		InputSchema: show.ToolSchema(showComponents...),
		Annotations: &mcpsdk.ToolAnnotations{ReadOnlyHint: true},
	}, s.show)
}

// showNow is the clock that stamps a component's At. Tests replace it.
var showNow = time.Now

func (s *server) show(ctx context.Context, req *mcpsdk.CallToolRequest, in json.RawMessage) (*mcpsdk.CallToolResult, any, error) {
	if err := show.Validate(in, showComponents...); err != nil {
		return nil, nil, err
	}
	var head struct {
		Component string `json:"component"`
	}
	_ = json.Unmarshal(in, &head) // Validate read it
	var (
		shown show.Shown
		err   error
	)
	switch head.Component {
	case show.Tasks:
		shown, err = s.resolveTasks(ctx, in)
	case show.Options:
		shown, err = s.resolveOptions(in)
	case show.Estimate:
		shown, err = s.resolveEstimate(ctx, in)
	case show.Spend:
		shown, err = s.resolveSpend(ctx, in)
	case show.Chart, show.Table:
		shown, err = s.resolveAgent(in)
	case show.Permissions:
		shown, err = resolvePermissions(in)
	default: // Validate refused it
		return nil, nil, fmt.Errorf("component %q is not drawn here", head.Component)
	}
	if err != nil {
		return nil, nil, err
	}
	shown.Component, shown.V = head.Component, show.Version
	shown.At = project.Stamp(showNow())
	if shown.Source == "" {
		shown.Source = show.SourceOrch
	}
	if shown.Wait {
		return s.waitShow(ctx, req, shown)
	}
	if _, err := s.opts.Show.Show(ctx, shown); err != nil {
		return nil, nil, fmt.Errorf("the desktop chat did not take the component: %w", err)
	}
	return textResult(show.Text(shown)), nil, nil
}

func textResult(text string) *mcpsdk.CallToolResult {
	return &mcpsdk.CallToolResult{Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: text}}}
}

var errNotImplemented = errors.New("not implemented")
