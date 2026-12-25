package main

import (
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// Closing the window hides it: the page, its conversations and what is being
// written in it stay alive, and the tray, the Dock and a second launch of orch
// bring the same window back.

// windowKeeper decides what a close does. Its funcs are the window's own
// methods, which wait for the main thread: they are called with mu released,
// and nothing here may be called from the main thread itself except in a new
// goroutine.
type windowKeeper struct {
	fullscreen      func() bool
	leaveFullscreen func()
	hide            func()
	show            func()

	mu sync.Mutex
	// hideAfterExit is set from a close until the window hides, which in full
	// screen is once it has left it. Only reveal gives the hide up: focus does
	// not, as leaving full screen may itself focus the window.
	hideAfterExit bool
}

// closing answers the window's closing event, whose cancel keeps Wails from
// destroying the window. One in full screen leaves it before it hides:
// hidden there, it would leave its Space empty and black. The hide is noted
// before asking, so full screen ending meanwhile finds it, and a close outside
// full screen clears what an earlier one left pending.
func (k *windowKeeper) closing(cancel func()) {
	cancel()
	k.mu.Lock()
	k.hideAfterExit = true
	k.mu.Unlock()
	if k.fullscreen() {
		k.leaveFullscreen()
		return
	}
	k.leftFullscreen()
}

// leftFullscreen hides a closed window, now out of full screen, once.
func (k *windowKeeper) leftFullscreen() {
	k.mu.Lock()
	hide := k.hideAfterExit
	k.hideAfterExit = false
	k.mu.Unlock()
	if hide {
		k.hide()
	}
}

// enteredFullscreen asks again for the exit of a window closed while it was
// still animating into full screen, when macOS ignores the first request. It
// cannot loop: each entry asks once, and the exit clears the pending hide.
func (k *windowKeeper) enteredFullscreen() {
	k.mu.Lock()
	leave := k.hideAfterExit
	k.mu.Unlock()
	if leave {
		k.leaveFullscreen()
	}
}

// reveal shows the window, wherever it was, and gives up a hide that was
// waiting for full screen to end.
func (k *windowKeeper) reveal() {
	k.mu.Lock()
	k.hideAfterExit = false
	k.mu.Unlock()
	k.show()
}

// bringToFront is reveal's show for the real window: un-minimised, visible
// and with the keyboard.
func bringToFront(w interface {
	IsMinimised() bool
	UnMinimise()
	Show() application.Window
	Focus()
}) {
	if w.IsMinimised() {
		w.UnMinimise()
	}
	w.Show()
	w.Focus()
}
