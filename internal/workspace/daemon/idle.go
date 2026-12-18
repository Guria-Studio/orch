package daemon

import (
	"sync"
	"time"
)

// idleTimeout is how long the daemon waits with no attached client and no
// live session before it exits (arch 002, C4 *Lifetime*).
const idleTimeout = 15 * time.Minute

// Clock arms one-shot timers. The daemon's idle exit takes one, so tests
// drive it with a fake instead of waiting 15 minutes.
type Clock interface {
	AfterFunc(d time.Duration, f func()) Timer
}

// Timer is an armed AfterFunc; Stop disarms it.
type Timer interface {
	Stop() bool
}

type realClock struct{}

func (realClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }

// idleWatch counts the daemon's attached clients and live sessions, and
// holds one timer while both are zero: no ticker, nothing polled (NFR-12).
// Runs (orch run) are not the daemon's children and are not counted (C10).
// The timer firing while still idle calls fire, once.
type idleWatch struct {
	mu       sync.Mutex
	clock    Clock
	after    time.Duration
	fire     func() // nil until start: counts change, nothing is armed
	clients  int
	sessions int
	timer    Timer
	gen      uint64 // bumped on every arm and disarm: a stale timer does nothing
	done     bool   // fired or stopped: never arms again
	// onChange, when set before serving, sees the counts after every change
	// (tests wait on it instead of sleeping).
	onChange func(clients, sessions int)
}

// start arms the watch with clock: from now on, being idle for after calls
// fire.
func (w *idleWatch) start(clock Clock, after time.Duration, fire func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clock, w.after, w.fire = clock, after, fire
	w.update()
}

// stop disarms the watch for good (the daemon is shutting down).
func (w *idleWatch) stop() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.done = true
	w.disarm()
}

// addClients changes the attached clients by n.
func (w *idleWatch) addClients(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.clients += n
	w.changed()
}

// setSessions records how many sessions are live.
func (w *idleWatch) setSessions(n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sessions = n
	w.changed()
}

func (w *idleWatch) changed() {
	w.update()
	if w.onChange != nil {
		w.onChange(w.clients, w.sessions)
	}
}

// update arms the timer when the daemon became idle and disarms it when it
// stopped being idle. Called with w.mu held.
func (w *idleWatch) update() {
	idle := w.clients == 0 && w.sessions == 0
	switch {
	case w.done || w.fire == nil:
	case idle && w.timer == nil:
		w.gen++
		gen := w.gen
		w.timer = w.clock.AfterFunc(w.after, func() { w.expired(gen) })
	case !idle && w.timer != nil:
		w.disarm()
	}
}

func (w *idleWatch) disarm() {
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.gen++
}

// expired is timer gen's end: when it is still the armed one (nothing
// attached or opened since), the daemon exits.
func (w *idleWatch) expired(gen uint64) {
	w.mu.Lock()
	if w.done || gen != w.gen {
		w.mu.Unlock()
		return
	}
	w.done = true
	w.timer = nil
	fire := w.fire
	w.mu.Unlock()
	fire()
}
