package local

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// PRMinInterval is the least time between two listings of one root.
const PRMinInterval = 60 * time.Second

// maxPRDetail caps PRSummary.Detail, in characters.
const maxPRDetail = 200

// ListPRsFunc lists a folder's open pull requests; vcs.ListOpenPRs is the
// real one.
type ListPRsFunc func(ctx context.Context, dir string, cfg vcs.Config, env []string) (vcs.PRList, error)

// PRListerOptions are what a PRLister is built with.
type PRListerOptions struct {
	List  ListPRsFunc // vcs.ListOpenPRs; tests count calls
	Env   []string    // the host's login environment (Options.Env)
	Clock func() time.Time
}

// PRLister lists the open pull requests of the folders a host serves.
//
// Summary never waits for the forge (arch 005 D3): it answers from a memory
// cache and, at most once per PRMinInterval per root and never while a
// listing of that root is in flight, starts a refresh in a goroutine. A
// failed refresh keeps the last ok listing and only changes State and
// Detail, so a forge outage or rate limit does not blank the sidebar.
// Close ends the refreshes in flight and waits for them.
type PRLister struct {
	opts    PRListerOptions
	ctx     context.Context // the listings' parent; Close cancels it
	cancel  context.CancelFunc
	mu      sync.Mutex
	closed  bool // Close ran: Summary starts no refresh
	entries map[string]*prEntry
	running sync.WaitGroup // refreshes in flight, for wait() and Close
}

// prEntry is one root's cached summary and its refresh bookkeeping.
type prEntry struct {
	sum      workspace.PRSummary
	started  time.Time // when the last refresh began, by Clock
	inFlight bool
}

// NewPRLister is a PRLister for o.
func NewPRLister(o PRListerOptions) *PRLister {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &PRLister{opts: o, ctx: ctx, cancel: cancel, entries: map[string]*prEntry{}}
}

// Summary is root's open pull requests as last listed: "pending" until the
// first listing ends. orch says root is an orch project, whose config.yaml
// names the forge; any other folder is resolved from its origin.
func (l *PRLister) Summary(root string, orch bool) workspace.PRSummary {
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[root]
	if !ok {
		e = &prEntry{sum: workspace.PRSummary{State: "pending", Open: []workspace.OpenPR{}}}
		l.entries[root] = e
	}
	now := l.opts.Clock()
	if !l.closed && !e.inFlight && (!ok || now.Sub(e.started) >= PRMinInterval) {
		e.inFlight, e.started = true, now
		l.running.Add(1)
		go l.refresh(root, orch, now)
	}
	return e.sum
}

// wait blocks until no refresh is in flight; tests call it instead of
// sleeping.
func (l *PRLister) wait() { l.running.Wait() }

// Close cancels the listings in flight and returns once their refreshes
// have ended, so no gh or glab it started still runs (they write under the
// host's HOME); Summary then answers from the cache and starts none. The
// owner closes it when it exits; a second Close does nothing.
func (l *PRLister) Close() {
	l.mu.Lock()
	l.closed = true // under mu: no refresh is added once Wait begins
	l.mu.Unlock()
	l.cancel()
	l.running.Wait()
}

// refresh lists root's open pull requests and stores the outcome.
func (l *PRLister) refresh(root string, orch bool, began time.Time) {
	defer l.running.Done()
	cfg, state := resolveForge(root, orch)
	var (
		list vcs.PRList
		err  error
	)
	if state == "" && l.opts.List != nil {
		ctx, cancel := context.WithTimeout(l.ctx, PRMinInterval)
		list, err = l.opts.List(ctx, root, cfg, l.opts.Env)
		cancel()
	} else if state == "" {
		state = "off"
	}

	l.mu.Lock()
	defer l.mu.Unlock()
	e := l.entries[root]
	e.inFlight = false
	switch {
	case state != "":
		e.sum = workspace.PRSummary{State: state, Open: []workspace.OpenPR{}}
	case err != nil:
		e.sum.State, e.sum.Detail = failureState(err), ""
		if e.sum.State != "no_cli" {
			e.sum.Detail = prDetail(err)
		}
	default:
		open := make([]workspace.OpenPR, 0, len(list.PRs))
		for _, p := range list.PRs {
			open = append(open, workspace.OpenPR{Number: p.Number, URL: p.URL, Title: p.Title, Branch: p.Branch})
		}
		e.sum = workspace.PRSummary{
			State:     "ok",
			Provider:  cfg.Provider,
			ReadAt:    began.UTC().Format(time.RFC3339),
			Open:      open,
			Truncated: list.Truncated,
		}
	}
}

// resolveForge is the CLI config to list root with, or, when root is not
// to be listed, the state that says why ("off" or "unsupported").
func resolveForge(root string, orch bool) (vcs.Config, string) {
	if orch {
		var v config.VCS
		if paths, err := config.ResolvePaths(root, "", ""); err == nil {
			if res, err := config.Load(paths.ConfigYAML, paths.Root); err == nil {
				v = res.Config.VCS
			}
		}
		switch v.Provider {
		case "local":
			return vcs.Config{}, "off"
		case "gitlab":
			return vcs.Config{Provider: "gitlab", Host: v.Host}, ""
		default:
			return vcs.Config{Provider: "github"}, ""
		}
	}
	r := vcs.DescribeRepo(root)
	host := strings.ToLower(r.Host)
	switch {
	case r.Remote == "":
		return vcs.Config{}, "off"
	case host == "github.com":
		return vcs.Config{Provider: "github"}, ""
	case strings.Contains(host, "gitlab"):
		return vcs.Config{Provider: "gitlab", Host: r.Host}, ""
	default:
		return vcs.Config{}, "unsupported"
	}
}

// failureState is the PRSummary state a listing error stands for.
func failureState(err error) string {
	var ce *vcs.CLIError
	if errors.As(err, &ce) {
		switch ce.Reason {
		case "not found in PATH":
			return "no_cli"
		case "not authenticated":
			return "no_auth"
		}
	}
	return "error"
}

// prDetail is err's last non-empty line, at most maxPRDetail characters.
func prDetail(err error) string {
	msg := strings.TrimSpace(err.Error())
	if i := strings.LastIndexByte(msg, '\n'); i >= 0 {
		msg = strings.TrimSpace(msg[i+1:])
	}
	if r := []rune(msg); len(r) > maxPRDetail {
		msg = string(r[:maxPRDetail])
	}
	return msg
}
