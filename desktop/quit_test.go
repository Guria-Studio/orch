package main

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func TestShouldAsk(t *testing.T) {
	for _, tt := range []struct {
		state quitState
		want  bool
	}{
		{quitState{}, false},
		{quitState{Files: 1}, true},
		{quitState{Turns: 1}, true},
		{quitState{Files: 2, Turns: 3}, true},
		{quitState{Approved: true}, false},
		{quitState{Approved: true, Files: 1}, false},
		{quitState{Approved: true, Turns: 1}, false},
		{quitState{Approved: true, Files: 2, Turns: 3}, false},
	} {
		if got := shouldAsk(tt.state); got != tt.want {
			t.Errorf("shouldAsk(%+v) = %v, want %v", tt.state, got, tt.want)
		}
	}
}

type fakeTimer struct {
	d       time.Duration
	fire    func()
	stopped bool
}

// fakeApp is the app around a quitter: what is pending in it, and what the
// quitter did to it.
type fakeApp struct {
	mu     sync.Mutex
	files  []UnsavedFile
	chats  []QuitChat
	did    []string // show, emit and quit, in order
	asked  []QuitAsk
	timers []*fakeTimer
}

func (a *fakeApp) note(what string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.did = append(a.did, what)
}

func (a *fakeApp) quitter(t *testing.T) *quitter {
	return &quitter{
		files: func() []UnsavedFile { return a.files },
		turns: func() []QuitChat { return a.chats },
		show:  func() { a.note("show") },
		emit: func(name string, data any) {
			ask, ok := data.(QuitAsk) // the type the event is registered with
			if name != "quit-asked" || !ok {
				t.Errorf("emitted %q with a %T", name, data)
			}
			a.note("emit")
			a.asked = append(a.asked, ask)
		},
		quit: func() { a.note("quit") },
		after: func(d time.Duration, fn func()) func() {
			timer := &fakeTimer{d: d, fire: fn}
			a.timers = append(a.timers, timer)
			return func() { timer.stopped = true }
		},
	}
}

// want checks everything the quitter has done, once its goroutines are idle.
func (a *fakeApp) want(t *testing.T, when string, did ...string) {
	t.Helper()
	synctest.Wait()
	a.mu.Lock()
	defer a.mu.Unlock()
	if !slices.Equal(a.did, did) {
		t.Errorf("%s: the quitter did %q, want %q", when, a.did, did)
	}
}

// running is how many timers would still go off.
func (a *fakeApp) running() (n int) {
	for _, timer := range a.timers {
		if !timer.stopped {
			n++
		}
	}
	return n
}

// ask is a request to quit that has to be answered no.
func ask(t *testing.T, q *quitter) {
	t.Helper()
	if q.shouldQuit() {
		t.Fatal("shouldQuit() = true with unsaved work and no answer")
	}
	synctest.Wait()
}

func oneFile() *fakeApp {
	return &fakeApp{files: []UnsavedFile{{Root: "/r", Path: "a.txt"}}}
}

func TestQuittingWithNothingPendingAsksNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &fakeApp{}
		if !a.quitter(t).shouldQuit() {
			t.Error("shouldQuit() = false with nothing pending")
		}
		a.want(t, "nothing pending")
		if len(a.timers) != 0 {
			t.Errorf("%d timers started", len(a.timers))
		}
	})
}

func TestQuittingWithSomethingPendingAsksThePage(t *testing.T) {
	for name, tt := range map[string]struct {
		app  *fakeApp
		want string
	}{
		"a file": {
			&fakeApp{files: []UnsavedFile{{Root: "/r", Path: "a.txt"}, {Root: "/r", Path: "b.txt", Kept: true}}},
			`{"round":1,"files":[{"root":"/r","path":"a.txt","kept":false},{"root":"/r","path":"b.txt","kept":true}],"chats":[]}`,
		},
		"a turn": {
			&fakeApp{chats: []QuitChat{{Agent: "claude", Folder: "/r"}}},
			`{"round":1,"files":[],"chats":[{"agent":"claude","folder":"/r"}]}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := tt.app
				ask(t, a.quitter(t))
				a.want(t, "asked to quit", "show", "emit")
				if len(a.timers) != 1 || a.timers[0].d != 3*time.Second || a.running() != 1 {
					t.Errorf("timers = %+v, want one of 3s running", a.timers)
				}
				if len(a.asked) != 1 {
					t.Fatalf("the page was asked %d times", len(a.asked))
				}
				b, err := json.Marshal(a.asked[0])
				if err != nil {
					t.Fatal(err)
				}
				if string(b) != tt.want {
					t.Errorf("the page got %s\nwant         %s", b, tt.want)
				}
			})
		})
	}
}

// show, emit and quit wait for the main thread, which is the one shouldQuit
// runs on: waiting for any of them there would freeze the app.
func TestShouldQuitDoesNotWaitForTheWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		hold := make(chan struct{})
		q.show = func() { <-hold; a.note("show") }
		ask(t, q) // a bubble with every goroutine blocked fails the test
		a.want(t, "the window is still not shown")
		close(hold)
		a.want(t, "once it is", "show", "emit")
	})
}

func TestAPageThatDoesNotAckDoesNotHoldTheQuit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		ask(t, q)
		a.timers[0].fire()
		a.want(t, "the time is up", "show", "emit", "quit")
		if !q.shouldQuit() {
			t.Error("shouldQuit() = false after the quitter itself quit")
		}
		// The page wakes up late.
		q.ack(1)
		q.answer(1, false, false)
		q.answer(1, true, false)
		if !q.shouldQuit() {
			t.Error("a late answer took the approval back")
		}
		a.want(t, "a late answer", "show", "emit", "quit")
	})
}

// The window never comes up, so the page is never asked.
func TestAWindowThatNeverShowsDoesNotHoldTheQuit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		hold := make(chan struct{})
		q.show = func() { <-hold }
		ask(t, q)
		a.timers[0].fire()
		a.want(t, "the time is up", "quit")
		close(hold)
		a.want(t, "the window shows while quitting", "quit")
	})
}

func TestAnAckLeavesThePersonAllTheTime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		ask(t, q)
		q.ack(1)
		if a.running() != 0 {
			t.Error("the timer runs on after the ack")
		}
		// It had already gone off and was waiting for the ack to finish.
		a.timers[0].fire()
		a.want(t, "acked", "show", "emit")
	})
}

func TestTheAnswerDecides(t *testing.T) {
	for _, acked := range []bool{true, false} {
		for _, yes := range []bool{true, false} {
			t.Run(map[bool]string{true: "acked", false: "not acked"}[acked]+map[bool]string{true: ", yes", false: ", no"}[yes], func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					a := oneFile()
					q := a.quitter(t)
					ask(t, q)
					if acked {
						q.ack(1)
					}
					q.answer(1, yes, false)
					// Only the first answer counts, and the time is not up any more.
					q.answer(1, yes, false)
					q.answer(1, !yes, false)
					if a.running() != 0 {
						t.Error("the timer runs on after the answer")
					}
					a.timers[0].fire()
					if yes {
						a.want(t, "yes", "show", "emit", "quit")
						if !q.shouldQuit() {
							t.Error("shouldQuit() = false after a yes")
						}
						return
					}
					a.want(t, "no", "show", "emit")
					ask(t, q)
					a.want(t, "asked to quit again", "show", "emit", "show", "emit")
					if got := a.asked[1].Round; got != 2 {
						t.Errorf("the second question is round %d, want 2", got)
					}
				})
			})
		}
	}
}

func TestOnlyTheCurrentRoundCounts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		// Nobody asked anything.
		for _, round := range []int{0, 1} {
			q.ack(round)
			q.answer(round, true, false)
		}
		a.want(t, "answers to no question")

		ask(t, q)
		q.ack(1)
		ask(t, q)
		if !a.timers[0].stopped || a.timers[1].stopped {
			t.Errorf("round 1's timer stopped = %v and round 2's %v, want only round 1's", a.timers[0].stopped, a.timers[1].stopped)
		}
		q.answer(1, true, false)
		q.answer(1, false, false)
		q.ack(1)
		q.ack(3)
		a.timers[0].fire()
		a.want(t, "round 1 speaks in round 2", "show", "emit", "show", "emit")
		if a.running() != 1 {
			t.Error("round 1 stopped round 2's timer")
		}
		q.answer(2, true, false)
		a.want(t, "round 2 answers", "show", "emit", "show", "emit", "quit")
	})
}

// A page that died with the question on screen does not hold the app.
func TestAskingAgainAfterAnAckStartsATimerAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		ask(t, q)
		q.ack(1)
		ask(t, q)
		if len(a.timers) != 2 || a.running() != 1 {
			t.Fatalf("%d timers, %d running; want 2 and 1", len(a.timers), a.running())
		}
		a.timers[1].fire()
		a.want(t, "the second time is up", "show", "emit", "show", "emit", "quit")
	})
}

// The person presses ⌘Q over and over at a page that does not answer: the 3
// seconds count from the first time.
func TestAskingAgainBeforeTheAckDoesNotStartOver(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		for range 3 {
			ask(t, q)
		}
		a.want(t, "asked three times", "show", "emit")
		if len(a.timers) != 1 || a.running() != 1 {
			t.Fatalf("%d timers, %d running; want the first one only", len(a.timers), a.running())
		}
		a.timers[0].fire()
		a.want(t, "the time is up", "show", "emit", "quit")
	})
}

// The page saves what it holds while the window shows.
func TestTheQuestionSaysWhatIsPendingOnceTheWindowShows(t *testing.T) {
	for name, tt := range map[string]struct {
		files []UnsavedFile
		chats []QuitChat
		did   []string
	}{
		"the draft is on disk":  {files: []UnsavedFile{{Root: "/r", Path: "a.txt", Kept: true}}, did: []string{"show", "emit"}},
		"a turn began":          {files: []UnsavedFile{}, chats: []QuitChat{{Agent: "claude", Folder: "/r"}}, did: []string{"show", "emit"}},
		"nothing is left to do": {did: []string{"show", "quit"}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := oneFile()
				q := a.quitter(t)
				hold := make(chan struct{})
				q.show = func() { <-hold; a.note("show") }
				ask(t, q)
				a.files, a.chats = tt.files, tt.chats
				close(hold)
				a.want(t, "the window shows", tt.did...)
				if tt.did[1] == "quit" {
					if a.running() != 0 {
						t.Error("the timer runs on while the app quits")
					}
					if !q.shouldQuit() {
						t.Error("shouldQuit() = false with nothing pending")
					}
					// Nobody approved anything: work that begins now is asked about.
					a.files = oneFile().files
					ask(t, q)
					return
				}
				if got := a.asked[0]; !slices.Equal(got.Files, tt.files) || !slices.Equal(got.Chats, tt.chats) {
					t.Errorf("the page was asked about %+v, want %+v and %+v", got, tt.files, tt.chats)
				}
			})
		})
	}
}

// The person saved the file with the question on screen and quit again.
func TestNothingLeftToAskEndsTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		ask(t, q)
		a.files = nil
		if !q.shouldQuit() {
			t.Error("shouldQuit() = false with nothing pending")
		}
		if a.running() != 0 {
			t.Error("the question's timer runs on while the app quits")
		}
		a.want(t, "nothing left", "show", "emit")
	})
}

func TestApproveSkipsTheQuestion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		q.approve()
		if !q.shouldQuit() {
			t.Error("shouldQuit() = false after approve")
		}
		a.want(t, "approved")
	})
}

// app.Quit asks shouldQuit again before it returns, on another goroutine: the
// main thread's.
func TestQuitAsksShouldQuitAgain(t *testing.T) {
	for name, end := range map[string]func(*quitter, *fakeApp){
		"yes":            func(q *quitter, _ *fakeApp) { q.answer(1, true, false) },
		"the time is up": func(_ *quitter, a *fakeApp) { a.timers[0].fire() },
	} {
		t.Run(name, func(t *testing.T) {
			a := oneFile()
			q := a.quitter(t)
			answers := make(chan bool, 1)
			q.quit = func() {
				main := make(chan bool)
				go func() { main <- q.shouldQuit() }()
				answers <- <-main
			}
			if q.shouldQuit() {
				t.Fatal("shouldQuit() = true with an unsaved file")
			}
			go end(q, a)
			select {
			case ok := <-answers:
				if !ok {
					t.Error("shouldQuit() = false while quitting")
				}
			case <-time.After(30 * time.Second):
				t.Fatal("quit and shouldQuit wait for each other")
			}
		})
	}
}

func TestThePageAcksAndAnswers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := oneFile()
		q := a.quitter(t)
		page := &Quit{quitter: q}
		ask(t, q)
		page.Ack(1)
		if a.running() != 0 {
			t.Error("Ack did not stop the timer")
		}
		page.Answer(1, true, false)
		a.want(t, "Answer(1, true)", "show", "emit", "quit")
	})
}

// The timer main() gives the quitter: fires once, and not after a stop.
func TestQuitTimer(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := newQuitter(nil, nil)
		fired := make(chan string, 4)
		q.after(quitAckTimeout, func() { fired <- "kept" })
		q.after(quitAckTimeout, func() { fired <- "stopped" })()
		<-time.After(quitAckTimeout - 1) // the bubble's clock
		synctest.Wait()
		if len(fired) != 0 {
			t.Error("it fired early")
		}
		<-time.After(time.Hour)
		if len(fired) != 1 || <-fired != "kept" {
			t.Error("want the timer that was not stopped, once")
		}
	})
}

// A func main() forgot would be a nil call on the main thread, at the quit.
func TestMainWiresTheQuitter(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	got, at := map[string]string{}, map[string]token.Pos{}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.KeyValueExpr:
			got[types.ExprString(n.Key)] = types.ExprString(n.Value)
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 {
				name := types.ExprString(n.Lhs[0])
				got[name], at[name] = types.ExprString(n.Rhs[0]), n.Pos()
			}
		case *ast.CallExpr:
			switch name := types.ExprString(n.Fun); name {
			case "application.NewService":
				got["service "+types.ExprString(n.Args[0])] = "bound"
			case "app.Run":
				at[name] = n.Pos()
			}
		}
		return true
	})
	for name, want := range map[string]string{
		"quitting":         "newQuitter(drafts.unsaved, chat.runningTurns)",
		"service drafts":   "bound", // the same one the question is about
		"service &Quit{…}": "bound",
		"quitter":          "quitting", // the one in Quit{…}
		"ShouldQuit":       "quitting.shouldQuit",
		"quitting.show":    "keeper.reveal",
		"quitting.emit":    "chat.emit",
		"quitting.quit":    "app.Quit",

		"quitting.update":        "updates.atQuit",
		"quitting.skip":          "updates.manager.Skip",
		"quitting.sessionEnding": "sessionEnding",
		"service updates":        "bound",
	} {
		if got[name] != want {
			t.Errorf("main() has %s = %q, want %q", name, got[name], want)
		}
	}
	// chat.emit is nil until main() sets it, and the copy would stay nil.
	for _, order := range [][2]string{
		{"chat.emit", "quitting.emit"},
		{"quitting.show", "app.Run"}, {"quitting.emit", "app.Run"}, {"quitting.quit", "app.Run"},
	} {
		first, then := at[order[0]], at[order[1]]
		if !first.IsValid() || !then.IsValid() || first >= then {
			t.Errorf("main() must have %s before %s", order[0], order[1])
		}
	}
}

// With a ready update and a server session known, quitting asks even with
// nothing else pending; atQuit is nil in every other case.
func TestQuittingAsksAboutTheUpdate(t *testing.T) {
	update := &QuitUpdate{Version: "v0.31.0", Servers: []ServerImpact{{Name: "build box", Sessions: 1}}}
	for name, c := range map[string]struct {
		without bool
		skipped int
	}{"and install": {}, "without installing": {without: true, skipped: 1}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := &fakeApp{}
				q := a.quitter(t)
				skipped := 0
				q.update, q.skip = func() *QuitUpdate { return update }, func() { skipped++ }
				ask(t, q)
				a.want(t, "quitting", "show", "emit")
				if got := a.asked[0].Update; got != update {
					t.Errorf("asked about %+v", got)
				}
				(&Quit{quitter: q}).Answer(1, true, c.without)
				a.want(t, "answered", "show", "emit", "quit")
				if !q.shouldQuit() || skipped != c.skipped || q.sessionWasEnding() {
					t.Errorf("skipped %d times, session ending %v", skipped, q.sessionWasEnding())
				}
			})
		})
	}
}

// A logout, restart or shutdown is never held for the update, and installs
// nothing; a question it raises for unsaved files says nothing of the update.
func TestSessionEndingIsNotAskedAboutTheUpdate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a := &fakeApp{}
		q := a.quitter(t)
		ending := true
		q.sessionEnding = func() bool { return ending }
		q.update = func() *QuitUpdate { return &QuitUpdate{Version: "v0.31.0"} }
		if !q.shouldQuit() {
			t.Fatal("a logout was held for an update")
		}
		if !q.sessionWasEnding() {
			t.Error("the helper would be started during a logout")
		}

		a.files = oneFile().files
		ask(t, q)
		if got := a.asked[0].Update; got != nil {
			t.Errorf("a logout's question holds %+v", got)
		}
		ending = false // the quit the answer asks for carries no reason
		q.answer(1, true, false)
		if !q.shouldQuit() || !q.sessionWasEnding() {
			t.Error("the answer forgot that a logout asked")
		}
		// Restart now, pressed later, installs.
		q.approve()
		if !q.shouldQuit() || q.sessionWasEnding() {
			t.Error("an earlier logout stops Restart now")
		}
	})
}

// The update is named in every question while quitting would install it, with
// sessions or not; only sessions raise the question by themselves. A question
// that did not name it installs nothing: it became ready after.
func TestQuitInstallsOnlyWhatTheQuestionNamed(t *testing.T) {
	for name, c := range map[string]struct {
		ready   *QuitUpdate
		skipped int
	}{
		"named":                {ready: &QuitUpdate{Version: "v0.31.0", Servers: []ServerImpact{}}},
		"ready after it asked": {skipped: 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				a := &fakeApp{files: oneFile().files}
				q := a.quitter(t)
				skipped := 0
				update := c.ready
				q.update, q.skip = func() *QuitUpdate { return update }, func() { skipped++ }
				ask(t, q)
				if got := a.asked[0].Update; got != c.ready {
					t.Errorf("asked about %+v", got)
				}
				update = &QuitUpdate{Version: "v0.31.0"}
				q.answer(1, true, false)
				if skipped != c.skipped {
					t.Errorf("skipped %d times, want %d", skipped, c.skipped)
				}
			})
		})
	}
	// With nothing else pending and no session, nothing is asked.
	a := &fakeApp{}
	q := a.quitter(t)
	q.update = func() *QuitUpdate { return &QuitUpdate{Version: "v0.31.0"} }
	if !q.shouldQuit() {
		t.Error("asked about an update that ends no session")
	}
}

// The update's own ways into quitting: without one of them Restart now quits
// by the quit question, a ready update is never installed, a new release is
// never downloaded or a switch changes nothing until the next launch.
func TestMainWiresTheUpdates(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	// wired[name] is what the func main() gives name calls, in order.
	wired, plain := map[string][]string{}, map[string]string{}
	calls := func(n ast.Node) (out []string) {
		ast.Inspect(n, func(n ast.Node) bool {
			if c, ok := n.(*ast.CallExpr); ok {
				out = append(out, types.ExprString(c))
			}
			return true
		})
		return out
	}
	ast.Inspect(file, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if len(n.Lhs) == 1 {
				name := types.ExprString(n.Lhs[0])
				plain[name] = types.ExprString(n.Rhs[0])
				if f, ok := n.Rhs[0].(*ast.FuncLit); ok {
					wired[name] = calls(f.Body)
				}
			}
		case *ast.CallExpr:
			if types.ExprString(n.Fun) == "app.OnShutdown" {
				if f, ok := n.Args[0].(*ast.FuncLit); ok {
					wired["app.OnShutdown"] = append(wired["app.OnShutdown"], calls(f.Body)...)
				}
			}
		}
		return true
	})
	for name, want := range map[string][]string{
		"updates.restart":     {"quitting.approve()", "app.Quit()"},
		"app.OnShutdown":      {"updates.shutdown(quitting.sessionWasEnding())"},
		"projects.prefsSaved": {"updates.manager.Reconsider(updatesCtx)"},
	} {
		for _, call := range want {
			if !slices.Contains(wired[name], call) {
				t.Errorf("main() gives %s %q, want it to call %s", name, wired[name], call)
			}
		}
	}
	if got := plain["desktopUpdates.after"]; got != "updates.manager.Checked" {
		t.Errorf("main() has desktopUpdates.after = %q", got)
	}
}
