package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/show"
)

// progressTicker paces the progress notifications of a waiting Options:
// every 15 s, so an agent whose MCP client times out idle calls keeps
// waiting (arch 004, D5). Tests replace it.
var progressTicker = func() (<-chan time.Time, func()) {
	t := time.NewTicker(15 * time.Second)
	return t.C, t.Stop
}

// errAbandoned is the result of an Options whose call ended before the
// operator answered.
var errAbandoned = errors.New("the operator was not asked: the call was abandoned")

// resolveOptions builds an Options component from the agent's question:
// choices numbered "1".."n" in order, labels kept as written. It waits.
func (s *server) resolveOptions(in json.RawMessage) (show.Shown, error) {
	var req show.OptionsIn
	if err := json.Unmarshal(in, &req); err != nil {
		return show.Shown{}, err
	}
	d := show.OptionsData{Question: req.Question, Choices: make([]show.Choice, 0, len(req.Choices))}
	for i, label := range req.Choices {
		d.Choices = append(d.Choices, show.Choice{ID: strconv.Itoa(i + 1), Label: label})
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return show.Shown{}, fmt.Errorf("encode the options: %w", err)
	}
	return show.Shown{Component: show.Options, Source: show.SourceAgent, Wait: true, Data: raw}, nil
}

// waitShow sends a waiting component and returns its outcome, sending a
// progress notification on every tick while it waits when the request
// carries a progress token. The call's context ending first closes the
// bridge connection, which the chat shows as cancelled.
func (s *server) waitShow(ctx context.Context, req *mcpsdk.CallToolRequest, shown show.Shown) (*mcpsdk.CallToolResult, any, error) {
	type answer struct {
		res show.Result
		err error
	}
	done := make(chan answer, 1)
	go func() {
		res, err := s.opts.Show.Show(ctx, shown)
		done <- answer{res, err}
	}()
	var (
		tick  <-chan time.Time
		token any
	)
	if req != nil && req.Params != nil && req.Session != nil {
		if token = req.Params.GetProgressToken(); token != nil {
			c, stop := progressTicker()
			defer stop()
			tick = c
		}
	}
	for n := 1; ; {
		select {
		case a := <-done:
			if ctx.Err() != nil {
				return nil, nil, errAbandoned
			}
			if a.err != nil {
				return nil, nil, fmt.Errorf("the desktop chat did not take the question: %w", a.err)
			}
			var d show.OptionsData
			_ = json.Unmarshal(shown.Data, &d) // resolveOptions wrote it
			return textResult(show.OptionsResult(d, a.res)), nil, nil
		case <-tick:
			_ = req.Session.NotifyProgress(ctx, &mcpsdk.ProgressNotificationParams{
				ProgressToken: token, Progress: float64(n), Message: "waiting for the operator to choose",
			})
			n++
		}
	}
}
