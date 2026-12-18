package daemon

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// F8.2.T3: a conversation outlives its attachment (arch 002, C11, D17).
// Every event goes into the session's log; chat.attach {id, from} replays
// it, then the state and the pending permissions, then live; chat.ack frees
// it. The test binary plays an agent (attachAgent) that can stream many
// messages and ask for permission.

// attachAgentEnv makes the test binary attachAgent; it reaches it through
// the daemon's environment, as fakeAgentEnv does.
const attachAgentEnv = "ORCH_DAEMON_ATTACH_AGENT"

func init() {
	if os.Getenv(attachAgentEnv) == "1" {
		attachAgent()
		os.Exit(0)
	}
}

// attachAgent answers initialize and session/new, and a prompt:
//   - "flood N SIZE": N agent_message_chunk updates "msg <i> " followed by
//     SIZE bytes of padding, then end_turn;
//   - "perm": a session/request_permission, then, once answered, an update
//     "granted: <option>" (or "cancelled") and end_turn;
//   - anything else: "echo: <text>" and end_turn.
func attachAgent() {
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(make([]byte, 64<<10), 16<<20)
	out := json.NewEncoder(os.Stdout)
	send := func(m map[string]any) { m["jsonrpc"] = "2.0"; _ = out.Encode(m) }
	say := func(text string) {
		send(map[string]any{"method": "session/update", "params": map[string]any{"sessionId": "s1",
			"update": map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": text}}}})
	}
	const permID = 9000
	var servers []acp.MCPServer // session/new's, for the show bridge (chat_show_test.go)
	for in.Scan() {
		var m struct {
			ID     *json.RawMessage `json:"id"`
			Method string           `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
				MCP []acp.MCPServer `json:"mcpServers"`
			} `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &m) != nil || m.ID == nil {
			continue
		}
		reply := func(result any) { send(map[string]any{"id": m.ID, "result": result}) }
		switch m.Method {
		case "initialize":
			reply(map[string]any{"protocolVersion": 1, "agentInfo": map[string]string{"name": "fake", "version": "1.0"}, "agentCapabilities": map[string]any{}})
		case "session/new":
			servers = m.Params.MCP
			reply(map[string]any{"sessionId": "s1"})
		case "session/prompt":
			text := ""
			if len(m.Params.Prompt) > 0 {
				text = m.Params.Prompt[0].Text
			}
			switch f := strings.Fields(text); {
			case len(f) == 3 && f[0] == "flood":
				n, _ := strconv.Atoi(f[1])
				size, _ := strconv.Atoi(f[2])
				pad := strings.Repeat("x", size)
				for i := range n {
					say(fmt.Sprintf("msg %d %s", i, pad))
				}
			case attachShow(text, servers, say):
			case text == "perm":
				send(map[string]any{"id": permID, "method": "session/request_permission", "params": map[string]any{
					"sessionId": "s1", "toolCall": map[string]string{"toolCallId": "t1", "title": "Edit note.txt"},
					"options": []any{
						map[string]string{"optionId": "yes", "name": "Allow", "kind": "allow_once"},
						map[string]string{"optionId": "no", "name": "Reject", "kind": "reject_once"},
					}}})
				answered := false
				for !answered && in.Scan() {
					var r struct {
						ID     int `json:"id"`
						Result struct {
							Outcome struct {
								Outcome  string `json:"outcome"`
								OptionID string `json:"optionId"`
							} `json:"outcome"`
						} `json:"result"`
					}
					if json.Unmarshal(in.Bytes(), &r) != nil || r.ID != permID {
						continue
					}
					answered = true
					if r.Result.Outcome.Outcome == "cancelled" {
						say("cancelled")
					} else {
						say("granted: " + r.Result.Outcome.OptionID)
					}
				}
				if !answered {
					return // stdin closed: the session is gone
				}
			default:
				say("echo: " + text)
			}
			reply(map[string]any{"stopReason": "end_turn"})
		default:
			send(map[string]any{"id": m.ID, "error": map[string]any{"code": -32601, "message": "method not found"}})
		}
	}
}

// nowClock fires every timer at once, on its own goroutine: live events go
// out without waiting, and nothing sleeps.
type nowClock struct{}

type noTimer struct{}

func (noTimer) Stop() bool { return false }

func (nowClock) AfterFunc(_ time.Duration, f func()) stream.Timer {
	go f()
	return noTimer{}
}

// manualClock fires a timer only when the test says so; armed receives each
// timer as it is set.
type manualClock struct {
	armed chan *manualTimer
}

type manualTimer struct {
	d  time.Duration
	f  func()
	mu sync.Mutex
	ok bool // still armed
}

func (t *manualTimer) Stop() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	was := t.ok
	t.ok = false
	return was
}

func (t *manualTimer) fire() {
	if t.Stop() {
		t.f()
	}
}

func (c *manualClock) AfterFunc(d time.Duration, f func()) stream.Timer {
	t := &manualTimer{d: d, f: f, ok: true}
	c.armed <- t
	return t
}

// attachFixture is a loopback daemon whose agents are attachAgent and whose
// chat batches run on clk, a client on it, and a folder it admits where
// "fake" is the agent.
func attachFixture(t *testing.T, clk stream.Clock) (fixture, *remote.Client, string) {
	t.Helper()
	t.Setenv(fakeAgentEnv, "")
	t.Setenv(attachAgentEnv, "1")
	f := startDaemon(t, func(d *Daemon) { d.chatClock = clk })
	t.Setenv(attachAgentEnv, "") // the test's own children are not agents
	c, _ := client(t, f)
	dir := agentFolder(t)
	if admitted, refused, err := c.SyncFolders(ctxT(t), "test-mac", []string{dir}); err != nil || len(admitted) != 1 || len(refused) != 0 {
		t.Fatalf("SyncFolders = %v, %v, %v", admitted, refused, err)
	}
	return f, c, dir
}

// logOf is chat session id's log in the daemon.
func logOf(t *testing.T, f fixture, id string) *chatLog {
	t.Helper()
	f.d.mu.Lock()
	defer f.d.mu.Unlock()
	cl := f.d.chatLogs[id]
	if cl == nil {
		t.Fatalf("no log for chat %s", id)
	}
	return cl
}

// waitLog waits, without sleeping, until cond holds of chat session id's
// log: every append and ack wakes it.
func waitLog(t *testing.T, f fixture, id, what string, cond func(*chatLog) bool) {
	t.Helper()
	cl := logOf(t, f, id)
	wake, cancel := cl.subscribe()
	defer cancel()
	for !cond(cl) {
		wait(t, wake, what)
	}
}

func pendingOf(cl *chatLog) []chat.Permission {
	_, p, _ := cl.snapshot()
	return p
}

// next is the next chunk rec got.
func (r *chatRec) next(t *testing.T, what string) workspace.ChatChunk {
	t.Helper()
	return wait(t, r.chunks, what)
}

// untilTurnEnd collects chunks up to and including the next turn_end.
func (r *chatRec) untilTurnEnd(t *testing.T) []workspace.ChatChunk {
	t.Helper()
	var got []workspace.ChatChunk
	for {
		c := r.next(t, "the turn's end")
		got = append(got, c)
		if c.Event.Kind == chat.KindTurnEnd {
			return got
		}
	}
}

// updateText is the text of an agent_message_chunk update, "" otherwise.
func updateText(c workspace.ChatChunk) string {
	if c.Event.Kind != chat.KindUpdate {
		return ""
	}
	var u struct { // session/update's params
		Update struct {
			Content struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"update"`
	}
	_ = json.Unmarshal(c.Event.Update, &u)
	return u.Update.Content.Text
}

// openAndExchange opens a conversation, attaches, has one turn ("hello")
// and waits until the client acked it; it returns the session id and the
// turn's last sequence, then detaches.
func openAndExchange(t *testing.T, f fixture, c *remote.Client, dir string) (string, int64) {
	t.Helper()
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = agents.Close(ctxT(t), opened.ID) })
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := agents.Send(ctxT(t), opened.ID, "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	turn := rec.untilTurnEnd(t)
	end := turn[len(turn)-1].Seq
	if end < 1 {
		t.Fatalf("turn end = %+v; want a logged sequence", turn[len(turn)-1])
	}
	waitLog(t, f, opened.ID, "the client's ack", func(cl *chatLog) bool { return cl.log.Acked() >= end })
	detach()
	return opened.ID, end
}

func TestChatReattachFromTheLastAckShowsEveryMessageSentWhileDetached(t *testing.T) {
	f, c, dir := attachFixture(t, nowClock{})
	agents := c.Agents()
	id, acked := openAndExchange(t, f, c, dir)

	// Detached: the agent streams 100 messages and ends its turn.
	if err := agents.Send(ctxT(t), id, "flood 100 16"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitLog(t, f, id, "the 100 messages and the turn's end in the log", func(cl *chatLog) bool { return cl.log.Last() >= acked+101 })

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), id, acked+1, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	got := rec.untilTurnEnd(t)
	if len(got) != 101 {
		t.Fatalf("replay = %d chunks; want the 100 messages and the turn's end", len(got))
	}
	for i, ch := range got[:100] {
		if ch.Seq != acked+1+int64(i) || ch.Gap != 0 || !strings.HasPrefix(updateText(ch), fmt.Sprintf("msg %d ", i)) {
			t.Fatalf("chunk %d = seq %d gap %d %q; want message %d at seq %d", i, ch.Seq, ch.Gap, updateText(ch), i, acked+1+int64(i))
		}
	}
	if end := got[100]; end.Seq != acked+101 || end.Event.StopReason != "end_turn" {
		t.Errorf("last chunk = %+v; want end_turn at %d", end, acked+101)
	}
	if st := rec.next(t, "the state after the replay"); st.Seq != 0 || st.Event.Kind != chat.KindState || st.Event.State == nil {
		t.Errorf("after the replay = %+v; want the session's state, unsequenced", st)
	}
	// The client acks what it showed: the log lets it go.
	waitLog(t, f, id, "the replay acked", func(cl *chatLog) bool { return cl.log.Acked() == acked+101 && cl.log.Len() == 0 })
}

func TestAckedChatEventsAreNotReplayed(t *testing.T) {
	f, c, dir := attachFixture(t, nowClock{})
	agents := c.Agents()
	id, acked := openAndExchange(t, f, c, dir)

	// From the very start: what was acked is gone, so the state comes first.
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), id, 1, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	if first := rec.next(t, "the first chunk"); first.Seq != 0 || first.Event.Kind != chat.KindState {
		t.Fatalf("first chunk after acking up to %d = %+v; want the state, nothing replayed", acked, first)
	}
	// Live goes on after it, from the sequence after the ack.
	if err := agents.Send(ctxT(t), id, "again"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	got := rec.untilTurnEnd(t)
	if got[0].Seq != acked+1 || updateText(got[0]) != "echo: again" {
		t.Errorf("first live chunk = %+v; want echo: again at %d", got[0], acked+1)
	}
}

func TestAPermissionAskedWhileDetachedWaitsForChatAnswer(t *testing.T) {
	f, c, dir := attachFixture(t, nowClock{})
	agents := c.Agents()
	id, acked := openAndExchange(t, f, c, dir)

	if err := agents.Send(ctxT(t), id, "perm"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitLog(t, f, id, "the permission request", func(cl *chatLog) bool { return len(pendingOf(cl)) == 1 })
	cl := logOf(t, f, id)
	asked := cl.log.Last()

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), id, acked+1, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	// The replay shows the request, then the state, then it again as pending.
	req := rec.next(t, "the replayed request")
	if req.Seq != acked+1 || req.Event.Kind != chat.KindPermission || req.Event.Permission == nil {
		t.Fatalf("replay = %+v; want the permission request at %d", req, acked+1)
	}
	if st := rec.next(t, "the state"); st.Event.Kind != chat.KindState {
		t.Fatalf("after the replay = %+v; want the state", st)
	}
	pend := rec.next(t, "the pending request")
	if pend.Seq != 0 || pend.Event.Kind != chat.KindPermission || pend.Event.Permission == nil || pend.Event.Permission.ID != req.Event.Permission.ID {
		t.Fatalf("pending = %+v; want request %s again, unsequenced", pend, req.Event.Permission.ID)
	}
	// Nothing answered it: the agent is still waiting.
	if p := pendingOf(cl); len(p) != 1 || cl.log.Last() != asked {
		t.Fatalf("before chat.answer: pending %v, last %d; want the request still waiting at %d", p, cl.log.Last(), asked)
	}

	if err := agents.Answer(ctxT(t), id, pend.Event.Permission.ID, "yes"); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	got := rec.untilTurnEnd(t)
	if len(got) != 3 || got[0].Event.Kind != chat.KindPermissionDone || got[0].Event.Choice != "yes" ||
		updateText(got[1]) != "granted: yes" || got[2].Event.StopReason != "end_turn" {
		t.Fatalf("after chat.answer = %+v; want permission_done yes, granted: yes, end_turn", got)
	}
	if p := pendingOf(cl); len(p) != 0 {
		t.Errorf("pending after the answer = %v; want none", p)
	}
}

func TestAClientThatNeverAcksSeesAGapPastTenMiB(t *testing.T) {
	f, c, dir := attachFixture(t, nowClock{})
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = agents.Close(ctxT(t), opened.ID) }()
	cl := logOf(t, f, opened.ID)
	base := cl.log.Last()

	// Nobody attached, nobody acks: 360 messages of 32 KiB are more than the
	// 10 MiB the log keeps.
	const n, size = 360, 32 << 10
	if err := agents.Send(ctxT(t), opened.ID, fmt.Sprintf("flood %d %d", n, size)); err != nil {
		t.Fatalf("Send: %v", err)
	}
	waitLog(t, f, opened.ID, "the flood in the log", func(cl *chatLog) bool { return cl.log.Last() >= base+n+1 })
	if cl.log.Bytes() > stream.AgentLogSize {
		t.Fatalf("log holds %d bytes; want at most %d", cl.log.Bytes(), stream.AgentLogSize)
	}

	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 1, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	gap := rec.next(t, "the gap")
	if gap.Seq != 1 || gap.Gap < 1 {
		t.Fatalf("first chunk = seq %d gap %d (%s); want a gap from 1", gap.Seq, gap.Gap, gap.Event.Kind)
	}
	got := rec.untilTurnEnd(t)
	want := gap.Seq + gap.Gap
	for _, ch := range got {
		if ch.Seq != want || ch.Gap != 0 {
			t.Fatalf("after the gap: chunk seq %d gap %d; want seq %d, contiguous", ch.Seq, ch.Gap, want)
		}
		want++
	}
	if want != base+n+2 {
		t.Errorf("the replay ended before %d; want up to the turn's end at %d", want, base+n+1)
	}
}

func TestLiveChatEventsWaitForTheBatchClock(t *testing.T) {
	clk := &manualClock{armed: make(chan *manualTimer, 16)}
	_, c, dir := attachFixture(t, clk)
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = agents.Close(ctxT(t), opened.ID) }()
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	defer detach()
	// The attach's own part goes out at once.
	if st := rec.next(t, "the state"); st.Event.Kind != chat.KindState {
		t.Fatalf("first chunk = %+v; want the state", st)
	}

	if err := agents.Send(ctxT(t), opened.ID, "hello"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	timer := wait(t, clk.armed, "the batch's timer")
	if timer.d != stream.AgentBatchDelay {
		t.Errorf("batch delay = %v; want %v", timer.d, stream.AgentBatchDelay)
	}
	if n := len(rec.chunks); n != 0 {
		t.Fatalf("%d chunks arrived before the batch's deadline; want none", n)
	}
	timer.fire()
	for {
		select {
		case ch := <-rec.chunks:
			if ch.Event.Kind == chat.KindTurnEnd {
				return
			}
		case t2 := <-clk.armed: // the turn's end landed after the first batch
			t2.fire()
		case <-ctxT(t).Done():
			t.Fatal("timed out waiting for the batched turn")
		}
	}
}
