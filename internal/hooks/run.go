package hooks

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Payload is what a hook reads on stdin: one JSON object. Fire sets Version
// and Event. Every other field is left out when empty or when its value is
// not in the set its name allows, since some of them come from the project's
// files. No title, note, error or finding is ever in it.
type Payload struct {
	Version     int    `json:"version"`
	Event       string `json:"event"`
	Project     string `json:"project,omitempty"`
	ProjectRoot string `json:"project_root,omitempty"`
	RunID       string `json:"run_id,omitempty"`
	TaskID      string `json:"task_id,omitempty"`
	// Reason is one of Reasons.
	Reason string `json:"reason,omitempty"`
	From   string `json:"from,omitempty"`
	To     string `json:"to,omitempty"`
	// Server is given already redacted.
	Server string `json:"server,omitempty"`
	// Status is one of Statuses.
	Status string `json:"status,omitempty"`
}

var (
	// Reasons are why: an agent's question, a hand-over's cause, a stuck
	// agent's state, a server's problem.
	Reasons = []string{"question", "stalled", "looping", "verify", "timeout", "ci", "down", "key", "failing"}
	// Statuses are how a run ended.
	Statuses = []string{"completed", "failed", "interrupted"}

	idValue     = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	routeValue  = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)
	serverValue = regexp.MustCompile(`^[A-Za-z0-9._:/\[\]-]{1,200}$`)
	rootValue   = regexp.MustCompile(`^[A-Za-z0-9._ /-]+$`)
)

// clean is p with every value outside its set left out.
func (p Payload) clean(event string) Payload {
	keep := func(v string, re *regexp.Regexp) string {
		if re.MatchString(v) {
			return v
		}
		return ""
	}
	oneOf := func(v string, set []string) string {
		if slices.Contains(set, v) {
			return v
		}
		return ""
	}
	return Payload{
		Version: 1, Event: event,
		Project:     keep(p.Project, idValue),
		ProjectRoot: keep(p.ProjectRoot, rootValue),
		RunID:       keep(p.RunID, idValue),
		TaskID:      keep(p.TaskID, idValue),
		Reason:      oneOf(p.Reason, Reasons),
		From:        keep(p.From, routeValue),
		To:          keep(p.To, routeValue),
		Server:      keep(p.Server, serverValue),
		Status:      oneOf(p.Status, Statuses),
	}
}

// maxRunning is how many hooks run at once; more are dropped.
const maxRunning = 4

// Runner runs the approved hooks of an event, in the background.
type Runner struct {
	hooks    []Hook
	approved func(hash string) bool
	status   string
	log      *slog.Logger

	running sync.WaitGroup
	slots   chan struct{}
	mu      sync.Mutex // the status file, and said
	said    map[string]bool

	// How long a hook has after SIGTERM, and how long Wait waits at most.
	grace, bound time.Duration
	// deadline ends one run of a hook.
	deadline func(Hook) (context.Context, context.CancelFunc)
	// onDrop, for tests, says a run was dropped.
	onDrop func()
	// kill signals a process group.
	kill func(int, syscall.Signal) error
}

// NewRunner runs hooks (from Load). approved answers for a Hook.Hash and is
// asked right before each run (approvals.Reader.Hook). statusPath
// (StatusPath) keeps each hook's last result, "" keeps none. A nil log is
// slog's default.
func NewRunner(hooks []Hook, approved func(hash string) bool, statusPath string, log *slog.Logger) *Runner {
	if log == nil {
		log = slog.Default()
	}
	r := &Runner{
		hooks: hooks, approved: approved, status: statusPath, log: log,
		slots: make(chan struct{}, maxRunning), said: map[string]bool{},
		grace: 2 * time.Second,
		kill:  syscall.Kill,
		deadline: func(h Hook) (context.Context, context.CancelFunc) {
			return context.WithTimeout(context.Background(), h.Timeout())
		},
	}
	for _, h := range hooks {
		r.bound = max(r.bound, h.Timeout())
	}
	r.bound += 3*r.grace + 5*time.Second
	return r
}

// Fire starts the hooks that name event and returns at once. Nothing that
// happens to a hook comes back to the caller.
func (r *Runner) Fire(event string, p Payload) {
	if !slices.Contains(Events, event) {
		return
	}
	data, err := json.Marshal(p.clean(event))
	if err != nil {
		r.log.Warn("hook not run", "event", event, "error", err)
		return
	}
	stdin := append(data, '\n') // one slice, only read by the runs
	for _, h := range r.hooks {
		if !slices.Contains(h.Events, event) {
			continue
		}
		r.running.Add(1)
		go func() {
			defer r.running.Done()
			r.run(h, event, stdin)
		}()
	}
}

// Wait returns once every hook started by Fire has ended, which each does
// within its timeout. Its own bound, a little over the longest timeout, is
// for one that cannot be ended.
func (r *Runner) Wait() {
	done := make(chan struct{})
	go func() {
		r.running.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(r.bound):
		r.log.Warn("leaving a hook that did not end")
	}
}

// run runs one hook for one event, if it is approved as it is now.
func (r *Runner) run(h Hook, event string, stdin []byte) {
	name := approvals.Printable(h.Command[0])
	// Hashed as near to the start as can be. It is started by its path: a
	// system that starts an open file (Linux) would change what a script
	// sees as its own name, and macOS has none.
	hash, err := h.Hash()
	if err != nil {
		r.log.Warn("hook not run: it cannot be read", "command", name, "error", approvals.Printable(err.Error()))
		return
	}
	if !r.approved(hash) {
		r.mu.Lock()
		defer r.mu.Unlock()
		if !r.said[hash] {
			r.said[hash] = true
			why := "new or changed, approve it with orch approve hooks"
			if Gone(h.Command[0]) {
				why = "the program is not there"
			}
			r.log.Warn("hook not run: "+why, "command", name)
		}
		return
	}
	select {
	case r.slots <- struct{}{}:
		defer func() { <-r.slots }()
	default:
		r.log.Warn("hook dropped: too many running", "event", event, "command", name)
		if r.onDrop != nil {
			r.onDrop()
		}
		return
	}
	result := r.exec(h, event, stdin)
	if result != "ok" {
		r.log.Warn("hook failed", "event", event, "command", name, "result", result)
	}
	if err := r.keep(hash, Result{Event: event, At: time.Now().UTC().Format(time.RFC3339), Result: result}); err != nil {
		r.log.Warn("hook result not saved", "error", approvals.Printable(err.Error()))
	}
}

// Gone says that there is no file at program.
func Gone(program string) bool {
	_, err := os.Stat(program)
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
}

// environment is orch's own, less the variables that name a task or a
// project, which a project chooses, plus the event.
func environment(event string) []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains([]string{"ORCH_TASK_ID", "ORCH_PROJECT_ID", "ORCH_PROJECT_ROOT", "ORCH_HOOK_EVENT"}, name)
	})
	return append(env, "ORCH_HOOK_EVENT="+event)
}

// exec runs the command and says how it went: "ok", "exit <n>", "timeout" or
// "not started". Its output goes to the null device.
func (r *Runner) exec(h Hook, event string, stdin []byte) string {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "not started"
	}
	ctx, cancel := r.deadline(h)
	defer cancel()
	// Not CommandContext: it would kill the leader alone.
	cmd := exec.Command(h.Command[0], h.Command[1:]...) // #nosec G204 -- the person's own argv, approved, no shell
	cmd.Dir = home
	cmd.Env = environment(event)
	cmd.Stdin = bytes.NewReader(stdin)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = r.grace
	if err := cmd.Start(); err != nil {
		return "not started"
	}
	// failed is cmd.Wait's answer, read once ended is closed.
	var failed error
	ended := make(chan struct{})
	go func() {
		failed = cmd.Wait()
		close(ended)
	}()

	select {
	case <-ended:
	case <-ctx.Done():
		group := -cmd.Process.Pid
		_ = r.kill(group, syscall.SIGTERM)
		select {
		case <-ended:
		case <-time.After(r.grace):
		}
		r.killGroup(group)
		<-ended
		return "timeout"
	}
	var exit *exec.ExitError
	switch {
	case errors.As(failed, &exit):
		if ws, ok := exit.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return fmt.Sprintf("exit %d", 128+int(ws.Signal()))
		}
		return fmt.Sprintf("exit %d", exit.ExitCode())
	case failed != nil && !errors.Is(failed, exec.ErrWaitDelay):
		return "not started"
	}
	return "ok"
}

// killGroup ends whatever is left of a group, the leader or what it started.
// It asks until nobody is left, for grace at most: a child being forked as
// the signal goes out can miss it.
func (r *Runner) killGroup(group int) {
	for end := time.Now().Add(r.grace); r.kill(group, syscall.SIGKILL) == nil && time.Now().Before(end); {
		time.Sleep(10 * time.Millisecond)
	}
}

// Result is a hook's last run. No output is kept: it can hold secrets.
type Result struct {
	Event string `json:"event"`
	At    string `json:"at"`
	// Result is "ok", "exit <n>", "timeout" or "not started".
	Result string `json:"result"`
}

// maxResults bounds the file: each edit of a hook is a new hash.
const maxResults = 100

// StatusPath is ~/.orch/hooks-status.json.
func StatusPath() (string, error) {
	dir, err := approvals.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "hooks-status.json"), nil
}

// LoadStatus is each hook's last result by Hook.Hash. A hook that never ran,
// or changed since it did, has none. No file is no results.
func LoadStatus(path string) (map[string]Result, error) {
	data, err := approvals.ReadPrivate(path, 0o022)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var all map[string]Result
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("%s cannot be read: %w", approvals.Printable(path), err)
	}
	return all, nil
}

func (r *Runner) keep(hash string, res Result) error {
	if r.status == "" {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	return approvals.Replace(r.status, func() ([]byte, error) {
		// A file that cannot be read holds nothing worth keeping.
		all, err := LoadStatus(r.status)
		if err != nil || all == nil {
			all = map[string]Result{}
		}
		all[hash] = res
		for len(all) > maxResults {
			oldest := hash
			for k, v := range all {
				if v.At < all[oldest].At {
					oldest = k
				}
			}
			if oldest == hash {
				break
			}
			delete(all, oldest)
		}
		return json.MarshalIndent(all, "", "  ")
	})
}
