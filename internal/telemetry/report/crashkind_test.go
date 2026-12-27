package report

import (
	"context"
	"os"
	"os/exec"
	"runtime/debug"
	"strings"
	"testing"
	"time"
)

// crashes are ways a process really dies, and the kind each is. The runtime
// words and shapes them in its own ways, so only a real one tells. Each must
// die in any build of the test, cgo and race detector included.
var crashes = map[string]struct {
	die  func()
	want Kind
}{
	"nil map write":              {nilMapWrite, NilMapWrite},
	"nil map write in goroutine": {func() { inGoroutine(nilMapWrite) }, NilMapWrite},
	"nil dereference":            {func() { var p *struct{ n int }; p.n++ }, NilDereference},
	"index":                      {func() { var s []int; _ = s[len(os.Args)] }, IndexOutOfRange},
	"slice":                      {func() { var s []int; _ = s[:len(os.Args)] }, SliceOutOfRange},
	"type assertion":             {func() { var v any = "x"; _ = v.(int) }, TypeAssertion},
	"type assertion of nil":      {func() { var v any; _ = v.(int) }, TypeAssertion},
	"divide by zero":             {func() { n := 0; _ = 1 / n }, DivideByZero},
	// Nothing in the list names a channel's misuse: a panic.
	"send on closed channel":  {func() { c := make(chan int); close(c); c <- 1 }, Panic},
	"close of closed channel": {func() { c := make(chan int); close(c); close(c) }, Panic},
	"stack overflow":          {func() { debug.SetMaxStack(1 << 16); deeper(0) }, StackOverflow}, //nolint:staticcheck // the crash asked for
}

func nilMapWrite() {
	var m map[string]int
	m["x"] = 1 //nolint:staticcheck // the crash asked for
}

func inGoroutine(f func()) {
	done := make(chan struct{})
	go func() { f(); close(done) }()
	<-done
}

func deeper(n int) int { return deeper(n+1) + n } //nolint:staticcheck // on purpose

// deadlockReport is what the runtime printed for a `<-c` on a nil channel. It
// is captured because a binary that links cgo, as this one does on Linux, never
// reports a deadlock: it hangs.
const deadlockReport = `fatal error: all goroutines are asleep - deadlock!

goroutine 1 [chan receive (nil chan)]:
main.main()
	/src/main.go:5 +0x24
`

func TestDeadlockKind(t *testing.T) {
	if got, _ := ParseCrash([]byte(deadlockReport)); got != Deadlock {
		t.Errorf("%s, want %s", kindNames[got], kindNames[Deadlock])
	}
}

func TestCrashKinds(t *testing.T) {
	for name, c := range crashes {
		t.Run(name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0])
			cmd.Env = append(os.Environ(), "REPORT_TEST_CHILD=crash", "REPORT_TEST_NAME="+name)
			out, err := cmd.CombinedOutput()
			if err == nil || ctx.Err() != nil {
				t.Fatalf("the child did not crash: %v", err)
			}
			got, _ := ParseCrash(out)
			if got != c.want {
				first, _, _ := strings.Cut(string(out), "\ngoroutine ")
				t.Errorf("%s, want %s; it printed:\n%s", kindNames[got], kindNames[c.want], first)
			}
		})
	}
}
