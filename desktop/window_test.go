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
