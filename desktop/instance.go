package main

import (
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// One orch runs per build kind: two copies would each save the settings they
// hold in memory over the other's. A second launch has the first one show its
// window, and exits inside application.New.

// instanceID is the name the running app is found by. A development build has
// its own, so it runs beside an installed one.
func instanceID(dev bool) string {
	if dev {
		return "us.tryorch.desktop.dev"
	}
	return "us.tryorch.desktop"
}

// singleInstance is Wails' single instance for this build kind, with reveal
// run in the first one when another is launched. What the second one sent (its
// arguments and folder) comes from another process and is not looked at.
func singleInstance(dev bool, reveal func()) *application.SingleInstanceOptions {
	return &application.SingleInstanceOptions{
		UniqueID: instanceID(dev),
		OnSecondInstanceLaunch: func(application.SecondInstanceData) {
			// Not waited for: Wails hands launches over from the main thread
			// through a channel of one slot, and reveal waits for that thread.
			go reveal()
		},
	}
}

// lateReveal is a reveal given out before there is a window to show:
// application.New takes the callback, and the window is made after it.
type lateReveal struct{ f atomic.Pointer[func()] }

func (l *lateReveal) set(f func()) { l.f.Store(&f) }

// call runs what set was given, or nothing before that.
func (l *lateReveal) call() {
	if f := l.f.Load(); f != nil {
		(*f)()
	}
}
