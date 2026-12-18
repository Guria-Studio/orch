package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/show"
)

// fakeTicker replaces the 15-second progress ticker with one the test
// drives; made counts the tickers started.
type fakeTicker struct {
	ch   chan time.Time
	made atomic.Int32
}

func useFakeTicker(t *testing.T) *fakeTicker {
	t.Helper()
	f := &fakeTicker{ch: make(chan time.Time)}
	old := progressTicker
	progressTicker = func() (<-chan time.Time, func()) {
		f.made.Add(1)
		return f.ch, func() {}
	}
	t.Cleanup(func() { progressTicker = old })
	return f
}

// optionsSession is a server with a bridge and a client that counts the
// progress notifications it gets.
func optionsSession(t *testing.T) (*mcpsdk.ClientSession, *fakeChat, chan *mcpsdk.ProgressNotificationParams) {
	t.Helper()
	chat := newFakeChat(t)
	root, backend := generatedProject(t, 1)
	opts := showServer(root, backend).opts
	opts.Show = chat.c
	srv, err := NewServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	st, ct := mcpsdk.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ss.Close() })
	progress := make(chan *mcpsdk.ProgressNotificationParams, 16)
	client := mcpsdk.NewClient(&mcpsdk.Implementation{Name: "orch-test", Version: "v0"}, &mcpsdk.ClientOptions{
		ProgressNotificationHandler: func(_ context.Context, r *mcpsdk.ProgressNotificationClientRequest) { progress <- r.Params },
	})
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cs.Close() })
	return cs, chat, progress
}

var twoChoices = map[string]any{"component": "options", "question": "Which?", "choices": []string{"A", "B"}}

// ask calls orch_show with args in the background.
func ask(cs *mcpsdk.ClientSession, args any, token any) chan *mcpsdk.CallToolResult {
	done := make(chan *mcpsdk.CallToolResult, 1)
	go func() {
		p := &mcpsdk.CallToolParams{Name: "orch_show", Arguments: args}
		if token != nil {
			p.SetProgressToken(token)
		}
		res, err := cs.CallTool(context.Background(), p)
		if err != nil {
			res = &mcpsdk.CallToolResult{IsError: true, Content: []mcpsdk.Content{&mcpsdk.TextContent{Text: err.Error()}}}
		}
		done <- res
	}()
	return done
}

func TestOptionsReturnTheOutcome(t *testing.T) {
	for _, c := range []struct{ outcome, choice, want string }{
		{show.OutcomeChosen, "2", "chosen: B"},
		{show.OutcomeDismissed, "", "dismissed"},
		{show.OutcomeCancelled, "", "cancelled"},
		{show.OutcomeTimedOut, "", "timed_out"},
	} {
		t.Run(c.outcome, func(t *testing.T) {
			cs, chat, _ := optionsSession(t)
			done := ask(cs, twoChoices, nil)
			r := chat.next(t)
			var d show.OptionsData
			_ = json.Unmarshal(r.Shown.Data, &d)
			if !r.Shown.Wait || r.Shown.Source != show.SourceAgent || d.Question != "Which?" ||
				len(d.Choices) != 2 || d.Choices[0] != (show.Choice{ID: "1", Label: "A"}) || d.Choices[1] != (show.Choice{ID: "2", Label: "B"}) {
				t.Fatalf("shown = %+v, data %+v", r.Shown, d)
			}
			_ = r.Reply(c.outcome, c.choice)
			res := <-done
			if res.IsError || !strings.HasPrefix(resultText(res), c.want+"\n") {
				t.Errorf("result = %q (error %v), want it to start %q", resultText(res), res.IsError, c.want)
			}
		})
	}
}

func TestOptionsSendProgressWhileWaiting(t *testing.T) {
	ticker := useFakeTicker(t)
	cs, chat, progress := optionsSession(t)
	done := ask(cs, twoChoices, "tok")
	r := chat.next(t)
	for range 3 {
		ticker.ch <- time.Now()
	}
	for i := range 3 {
		select {
		case p := <-progress:
			if p.ProgressToken != "tok" || p.Progress != float64(i+1) {
				t.Errorf("progress %d = %+v", i, p)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("progress notification %d never came", i+1)
		}
	}
	_ = r.Reply(show.OutcomeChosen, "1")
	if res := <-done; !strings.HasPrefix(resultText(res), "chosen: A") {
		t.Errorf("result = %q", resultText(res))
	}
}

func TestOptionsWithoutAProgressTokenSendNone(t *testing.T) {
	ticker := useFakeTicker(t)
	cs, chat, progress := optionsSession(t)
	done := ask(cs, twoChoices, nil)
	r := chat.next(t)
	_ = r.Reply(show.OutcomeChosen, "1")
	<-done
	if n := ticker.made.Load(); n != 0 {
		t.Errorf("%d tickers started without a progress token", n)
	}
	select {
	case p := <-progress:
		t.Errorf("progress %+v without a token", p)
	default:
	}
}

// The agent abandoning the call (its context ends) hangs up on the chat,
// which then shows the Options as cancelled.
func TestAnAbandonedOptionsClosesTheBridge(t *testing.T) {
	chat := newFakeChat(t)
	root, backend := generatedProject(t, 1)
	s := showServer(root, backend)
	s.opts.Show = chat.c
	ctx, cancel := context.WithCancel(context.Background())
	type out struct {
		res *mcpsdk.CallToolResult
		err error
	}
	done := make(chan out, 1)
	go func() {
		args, _ := json.Marshal(twoChoices)
		res, _, err := s.show(ctx, &mcpsdk.CallToolRequest{Params: &mcpsdk.CallToolParamsRaw{Name: "orch_show", Arguments: args}}, args)
		done <- out{res, err}
	}()
	r := chat.next(t)
	cancel()
	select {
	case <-r.Closed():
	case <-time.After(10 * time.Second):
		t.Fatal("the bridge connection stayed open")
	}
	o := <-done
	if o.err == nil || !strings.Contains(o.err.Error(), "the operator was not asked: the call was abandoned") {
		t.Errorf("show = %v, %v; want the abandoned error", o.res, o.err)
	}
}

func TestOptionsLabelsComeBackAsWritten(t *testing.T) {
	cs, chat, _ := optionsSession(t)
	markup := "<img src=x onerror=alert(1)>"
	done := ask(cs, map[string]any{"component": "options", "question": "[x](javascript:alert(1))", "choices": []string{"A", markup}}, nil)
	r := chat.next(t)
	var d show.OptionsData
	_ = json.Unmarshal(r.Shown.Data, &d)
	if d.Question != "[x](javascript:alert(1))" || d.Choices[1].Label != markup {
		t.Errorf("data = %+v", d)
	}
	_ = r.Reply(show.OutcomeChosen, "2")
	if res := <-done; !strings.HasPrefix(resultText(res), "chosen: "+markup+"\n") {
		t.Errorf("result = %q", resultText(res))
	}
}
