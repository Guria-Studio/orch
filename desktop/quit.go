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
// server: quitting only detaches from it. With an update ready to install at
// quit (updateservice.go) it also asks when a server session is known, since
// the new app ends those, and every question names the update: one that did
// not installs nothing. A logout, restart or shutdown is never asked about the
// update, and installs nothing.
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
	Update   bool // an update to install would end server sessions
}

func shouldAsk(s quitState) bool {
	return !s.Approved && (s.Files > 0 || s.Turns > 0 || s.Update)
}

// QuitAsk is the "quit-asked" event: the page shows the question, calls
// Quit.Ack with Round at once and Quit.Answer when the person decides. The
// lists are never null. A file with Kept false has no copy of its last text:
// quitting loses it.
type QuitAsk struct {
	Round int           `json:"round"`
	Files []UnsavedFile `json:"files"`
	Chats []QuitChat    `json:"chats"`
	// Update is the update quitting would install and the server sessions it
	// would end, absent when quitting installs none.
	Update *QuitUpdate `json:"update,omitempty"`
}

// QuitUpdate is the update part of the quit question.
type QuitUpdate struct {
	Version string         `json:"version"`
	Servers []ServerImpact `json:"servers"`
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
	// update is the update part of a question, or nil, from memory only;
	// sessionEnding whether the computer's session is ending; skip is Quit
	// without installing. main() sets them.
	update        func() *QuitUpdate
	sessionEnding func() bool
	skip          func()

	mu       sync.Mutex
	approved bool
	round    int    // the last question's number, from 1
	open     bool   // that question has no answer yet
	acked    bool   // and the page shows it
	stop     func() // stops its timer
	asking   *QuitUpdate
	named    bool // the question on screen names it
	// ending is that the quit under way is, or began as, a logout or
	// shutdown.
	ending bool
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
	ending := q.sessionEnding != nil && q.sessionEnding()
	var update *QuitUpdate
	if !ending && q.update != nil {
		update = q.update()
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	// A quit the person has just approved keeps what its question began as.
	q.ending = ending || q.approved && q.ending
	q.asking = update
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
	q.open, q.acked, q.named = true, false, false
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
	update := q.asking
	if current {
		q.named = update != nil
	}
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

			Update: update,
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
func (q *quitter) answer(round int, quit, withoutInstalling bool) {
	q.mu.Lock()
	counts := q.isOpen(round)
	named := q.named
	if counts {
		q.end()
		q.approved = q.approved || quit
	}
	q.mu.Unlock()
	if counts && quit {
		if (withoutInstalling || !named) && q.skip != nil {
			q.skip()
		}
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
		// Nobody was asked: nothing is installed.
		if q.skip != nil {
			q.skip()
		}
		log.Printf("orch-desktop: the window did not show the quit question in %s; quitting", quitAckTimeout)
		q.quit()
	}
}

// approve lets the app quit without asking, for a caller that has asked the
// person itself.
func (q *quitter) approve() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.approved, q.ending = true, false
}

// sessionWasEnding says whether the quit under way is a logout or shutdown.
func (q *quitter) sessionWasEnding() bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.ending
}

// pending is shouldAsk of now. q.mu is held, as in isOpen and end.
func (q *quitter) pending(files []UnsavedFile, chats []QuitChat) bool {
	return shouldAsk(quitState{Approved: q.approved, Files: len(files), Turns: len(chats), Update: q.asking != nil && len(q.asking.Servers) > 0})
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

// Answer is bound: the person's answer to the question of round;
// withoutInstalling is Quit without installing the ready update.
func (s *Quit) Answer(round int, quit, withoutInstalling bool) {
	s.quitter.answer(round, quit, withoutInstalling)
}
