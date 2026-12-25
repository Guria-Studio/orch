package main

import (
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// fakeWindow records what a windowKeeper does to it.
type fakeWindow struct {
	full  bool
	calls []string
}

func (w *fakeWindow) did(call string) func() {
	return func() { w.calls = append(w.calls, call) }
}

func (w *fakeWindow) keeper() *windowKeeper {
	return &windowKeeper{
		fullscreen:      func() bool { return w.full },
		leaveFullscreen: w.did("leave full screen"),
		hide:            w.did("hide"),
		show:            w.did("show"),
	}
}

func (w *fakeWindow) want(t *testing.T, when string, calls ...string) {
	t.Helper()
	if !slices.Equal(w.calls, calls) {
		t.Errorf("%s: the window was asked %q, want %q", when, w.calls, calls)
	}
}

func TestClosingCancelsThenHides(t *testing.T) {
	w := &fakeWindow{}
	w.keeper().closing(w.did("cancel"))
	w.want(t, "closing", "cancel", "hide")
}

func TestClosingInFullScreenHidesOnceItHasEnded(t *testing.T) {
	w := &fakeWindow{full: true}
	k := w.keeper()

	k.closing(w.did("cancel"))
	w.want(t, "closing in full screen", "cancel", "leave full screen")

	w.full = false
	k.leftFullscreen()
	w.want(t, "once full screen ended", "cancel", "leave full screen", "hide")

	// The next time full screen ends, nobody closed anything.
	k.leftFullscreen()
	w.want(t, "leaving full screen again", "cancel", "leave full screen", "hide")
}

// macOS can ignore the exit a close asked for. The next close hides the
// window, and nothing of the first is left to hide it again: not even when
// Wails' Dock handler is what shows it, which goes past reveal.
func TestAnIgnoredExitDoesNotOutliveTheNextClose(t *testing.T) {
	for name, showAgain := range map[string]func(*fakeWindow, *windowKeeper){
		"reveal":   func(_ *fakeWindow, k *windowKeeper) { k.reveal() },
		"the Dock": func(w *fakeWindow, _ *windowKeeper) { w.did("show")() },
	} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWindow{full: true}
			k := w.keeper()
			k.closing(w.did("cancel"))
			w.full = false // left with no event for it
			k.closing(w.did("cancel"))
			showAgain(w, k)
			want := []string{"cancel", "leave full screen", "cancel", "hide", "show"}
			w.want(t, "shown again", want...)

			w.full = true
			k.enteredFullscreen()
			w.full = false
			k.leftFullscreen()
			w.want(t, "in and out of full screen", want...)
		})
	}
}

// Full screen ends on its own while closing asks about it.
func TestFullScreenEndingDuringACloseHidesOnce(t *testing.T) {
	for name, answer := range map[string]bool{"just after the answer": true, "just before it": false} {
		t.Run(name, func(t *testing.T) {
			w := &fakeWindow{}
			k := w.keeper()
			k.fullscreen = func() bool {
				k.leftFullscreen()
				return answer
			}
			hides := func() (n int) {
				for _, c := range w.calls {
					if c == "hide" {
						n++
					}
				}
				return n
			}
			k.closing(w.did("cancel"))
			if hides() != 1 {
				t.Errorf("closing asked the window %q, want one hide", w.calls)
			}
			k.leftFullscreen() // the next time full screen ends, nobody closed anything
			if hides() != 1 {
				t.Errorf("after the next exit the window was asked %q, want one hide", w.calls)
			}
		})
	}
}

// A close while the window animates into full screen: the exit it asks for is
// ignored, so it is asked again once the window is in.
func TestEnteringFullScreenWithAPendingHideLeavesAgain(t *testing.T) {
	w := &fakeWindow{full: true}
	k := w.keeper()
	k.closing(w.did("cancel"))
	k.enteredFullscreen()
	w.want(t, "entered with a hide pending", "cancel", "leave full screen", "leave full screen")
	w.full = false
	k.leftFullscreen()
	w.want(t, "once full screen ended", "cancel", "leave full screen", "leave full screen", "hide")
}

func TestEnteringFullScreenAloneDoesNothing(t *testing.T) {
	w := &fakeWindow{full: true}
	w.keeper().enteredFullscreen()
	w.want(t, "entering full screen")
}

func TestLeavingFullScreenAloneHidesNothing(t *testing.T) {
	w := &fakeWindow{}
	w.keeper().leftFullscreen()
	w.want(t, "leaving full screen")
}

func TestRevealCancelsThePendingHide(t *testing.T) {
	w := &fakeWindow{full: true}
	k := w.keeper()
	k.closing(w.did("cancel"))
	k.reveal()
	w.full = false
	k.leftFullscreen()
	w.want(t, "a reveal before full screen ended", "cancel", "leave full screen", "show")
}

// nativeWindow stands for the Wails window bringToFront shows.
type nativeWindow struct {
	fakeWindow
	minimised bool
}

func (w *nativeWindow) IsMinimised() bool        { return w.minimised }
func (w *nativeWindow) UnMinimise()              { w.did("un-minimise")() }
func (w *nativeWindow) Show() application.Window { w.did("show")(); return nil }
func (w *nativeWindow) Focus()                   { w.did("focus")() }

func TestBringToFront(t *testing.T) {
	hidden := &nativeWindow{}
	bringToFront(hidden)
	hidden.want(t, "a hidden window", "show", "focus")

	minimised := &nativeWindow{minimised: true}
	bringToFront(minimised)
	minimised.want(t, "a minimised window", "un-minimise", "show", "focus")
}
