package main

import (
	"log"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Quitting asks first when there are files with unsaved changes or a local
// conversation in the middle of a turn. A local `orch run` is no reason to
// ask, since it goes on without the app, and neither is a conversation on a
// server: quitting only detaches from it.
//
// Every way to quit (⌘Q, the tray, the Dock, a logout, SIGTERM) reaches
// Options.ShouldQuit, on the main thread, where nothing can wait for the page.
// So the answer there is no, the page is asked, and the app quits when it says
// so or when it says nothing. What follows from that:
//   - macOS tells the person that orch interrupted the logout;
//   - Wails attends the first SIGTERM or SIGINT only (its
//     internal/signal/signal.go): once that one was answered no, the page's
//     answer, the timer, another way to quit or a kill ends the app, not a
//     second signal.

// quitAckTimeout is how long the page has to show the question. One that is
// dead, blank or still loading does not hold the quit.
const quitAckTimeout = 3 * time.Second

// quitState is what decides whether quitting asks.
type quitState struct {
	Approved bool // the person said yes already
	Files    int  // files with unsaved changes, those with a draft on disk too
	Turns    int  // local conversations in the middle of a turn
}

func shouldAsk(s quitState) bool {
	return !s.Approved && (s.Files > 0 || s.Turns > 0)
}

// QuitAsk is the "quit-asked" event: the page shows the question, calls
// Quit.Ack with Round at once and Quit.Answer when the person decides. The
// lists are never null. A file with Kept false has no copy of its last text:
// quitting loses it.
type QuitAsk struct {
	Round int           `json:"round"`
	Files []UnsavedFile `json:"files"`
	Chats []QuitChat    `json:"chats"`
}

// Registered so `wails3 generate bindings` types the page's listener.
func init() { application.RegisterEvent[QuitAsk]("quit-asked") }

// quitter decides whether the app may quit. show, emit and quit wait for the
// main thread: they are called with mu released and never by shouldQuit, which
// runs on it. files and turns run on it too and must not wait.
type quitter struct {
	files func() []UnsavedFile
	turns func() []QuitChat
	show  func()
	emit  func(name string, data any)
	quit  func()
	after func(d time.Duration, fn func()) (stop func())

	mu       sync.Mutex
	approved bool
	round    int    // the last question's number, from 1
	open     bool   // that question has no answer yet
	acked    bool   // and the page shows it
	stop     func() // stops its timer
}

// newQuitter leaves show, emit and quit to main(): they need the application.
func newQuitter(files func() []UnsavedFile, turns func() []QuitChat) *quitter {
	return &quitter{files: files, turns: turns, after: func(d time.Duration, fn func()) func() {
		t := time.AfterFunc(d, fn)
		return func() { t.Stop() }
	}}
}

// shouldQuit is Options.ShouldQuit. Asked again before the page shows the
// question, it lets the timer that is running go on: with a new one, pressing
// ⌘Q over and over would keep a dead page alive. Asked again with the question
// on screen it starts a new round: a page that died after its ack does not hold
// the app.
func (q *quitter) shouldQuit() bool {
	files, chats := q.files(), q.turns()
	q.mu.Lock()
	defer q.mu.Unlock()
	pending := q.pending(files, chats)
	if pending && q.open && !q.acked {
		return false
	}
	if q.open {
		q.end()
	}
	if !pending {
		return true
	}
	q.round++
	q.open, q.acked = true, false
	round := q.round
	q.stop = q.after(quitAckTimeout, func() { q.expire(round) })
	go q.ask(round)
	return false
}

// ask shows the window, since a hidden page may be throttled, and then asks
// about what is pending by then: a draft may have reached the disk meanwhile.
// With nothing left to ask about it quits. If the time was up first, it does
// neither.
func (q *quitter) ask(round int) {
	q.show()
	files, chats := q.files(), q.turns()
	q.mu.Lock()
	current, pending := q.isOpen(round), q.pending(files, chats)
	if current && !pending {
		q.end()
	}
	q.mu.Unlock()
	switch {
	case !current:
	case pending:
		q.emit("quit-asked", QuitAsk{
			Round: round,
			Files: append([]UnsavedFile{}, files...),
			Chats: append([]QuitChat{}, chats...),
		})
	default:
		q.quit() // it asks shouldQuit again: nobody approved work that begins now
	}
}

// ack is the page showing the question of round: from then on the person has
// all the time they need.
func (q *quitter) ack(round int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.isOpen(round) {
		q.acked = true
		q.stop()
	}
}

// answer ends the question of round; the first answer counts.
func (q *quitter) answer(round int, quit bool) {
	q.mu.Lock()
	counts := q.isOpen(round)
	if counts {
		q.end()
		q.approved = q.approved || quit
	}
	q.mu.Unlock()
	if counts && quit {
		q.quit()
	}
}

// expire quits when the page did not show the question of round in time. The
// drafts are on disk, except those with Kept false: only the page had them.
func (q *quitter) expire(round int) {
	q.mu.Lock()
	// The timer can go off while an ack holds mu, too late to be stopped.
	late := q.isOpen(round) && !q.acked
	if late {
		q.end()
		q.approved = true
	}
	q.mu.Unlock()
	if late {
		log.Printf("orch-desktop: the window did not show the quit question in %s; quitting", quitAckTimeout)
		q.quit()
	}
}

// approve lets the app quit without asking, for a caller that has asked the
// person itself.
func (q *quitter) approve() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.approved = true
}

// pending is shouldAsk of now. q.mu is held, as in isOpen and end.
func (q *quitter) pending(files []UnsavedFile, chats []QuitChat) bool {
	return shouldAsk(quitState{Approved: q.approved, Files: len(files), Turns: len(chats)})
}

// isOpen says whether round is the current question and has no answer.
func (q *quitter) isOpen(round int) bool { return q.open && q.round == round }

func (q *quitter) end() {
	q.open = false
	q.stop()
}

// Quit is the page's side of the quit question (bound as a service).
type Quit struct{ quitter *quitter }

// Ack is bound: the page shows the question of round.
func (s *Quit) Ack(round int) { s.quitter.ack(round) }

// Answer is bound: the person's answer to the question of round.
func (s *Quit) Answer(round int, quit bool) { s.quitter.answer(round, quit) }
