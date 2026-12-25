package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestInstanceIDsDiffer(t *testing.T) {
	release, dev := instanceID(false), instanceID(true)
	if release != "us.tryorch.desktop" || dev != "us.tryorch.desktop.dev" {
		t.Errorf("ids = %q and %q", release, dev)
	}
	for _, dev := range []bool{false, true} {
		if got := singleInstance(dev, func() {}).UniqueID; got != instanceID(dev) {
			t.Errorf("dev %v: UniqueID = %q, want %q", dev, got, instanceID(dev))
		}
	}
}

// Wails calls OnSecondInstanceLaunch from the one goroutine that empties a
// channel of one slot, which the main thread fills: a callback that waited for
// the main thread could stop both.
func TestSecondLaunchDoesNotWaitForReveal(t *testing.T) {
	revealing, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	opts := singleInstance(false, func() {
		close(revealing)
		<-release
	})
	returned := make(chan struct{})
	go func() {
		opts.OnSecondInstanceLaunch(application.SecondInstanceData{Args: []string{"orch", "--anything"}})
		close(returned)
	}()
	for what, done := range map[string]chan struct{}{"the window was not revealed": revealing, "the callback did not return": returned} {
		select {
		case <-done:
		case <-time.After(30 * time.Second):
			t.Fatal(what)
		}
	}
}

func TestRevealBeforeTheWindowExists(t *testing.T) {
	var late lateReveal
	late.call() // no window yet: nothing to show, and no panic

	shown := 0
	late.set(func() { shown++ })
	late.call()
	if shown != 1 {
		t.Errorf("shown %d times, want 1: only the call after set", shown)
	}
}

// mainCalls is every call in main(), in the order it is written.
func mainCalls(t *testing.T) []*ast.CallExpr {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var calls []*ast.CallExpr
	for _, d := range file.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && fn.Name.Name == "main" {
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					calls = append(calls, c)
				}
				return true
			})
		}
	}
	return calls
}

// What main() does in an order that matters and that nothing else checks.
func TestMainOrder(t *testing.T) {
	calls := mainCalls(t)
	at := func(name string) token.Pos {
		for _, c := range calls {
			if types.ExprString(c.Fun) == name {
				return c.Pos()
			}
		}
		t.Fatalf("main() does not call %s", name)
		return token.NoPos
	}
	for _, tt := range []struct{ first, then, why string }{
		{"runAskpassIfRequested", "loadSettings", "ssh's helper reads no settings"},
		{"runAskpassIfRequested", "application.New", "ssh's helper must answer while the first instance holds the lock"},
		{"application.New", "projects.asideSettings", "a second launch ends in New and must not move the running one's file"},
		{"app.Menu.Set", "app.Run", "without a menu of its own the app gets Wails', with Reload"},
	} {
		if at(tt.first) >= at(tt.then) {
			t.Errorf("%s must come before %s: %s", tt.first, tt.then, tt.why)
		}
	}
}

// Wails' own listener destroys the window, and only a hook runs before it.
func TestClosingIsAHook(t *testing.T) {
	found := 0
	for _, c := range mainCalls(t) {
		for _, arg := range c.Args {
			if types.ExprString(arg) != "wevents.Common.WindowClosing" {
				continue
			}
			found++
			if sel, ok := c.Fun.(*ast.SelectorExpr); !ok || sel.Sel.Name != "RegisterHook" {
				t.Errorf("WindowClosing is given to %s, want RegisterHook", types.ExprString(c.Fun))
			}
		}
	}
	if found != 1 {
		t.Errorf("main() registers WindowClosing %d times, want 1", found)
	}
}
