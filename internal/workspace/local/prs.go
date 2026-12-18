package local

import (
	"context"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// PRMinInterval is the least time between two listings of one root.
const PRMinInterval = 60 * time.Second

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
// Skeleton (F13.1): one synchronous listing per root, kept forever;
// F13.5.T3 replaces the body under the same contract.
type PRLister struct {
	opts    PRListerOptions
	mu      sync.Mutex
	entries map[string]prEntry
}

type prEntry struct {
	list   vcs.PRList
	readAt time.Time
}

// NewPRLister is a PRLister for o.
func NewPRLister(o PRListerOptions) *PRLister {
	if o.Clock == nil {
		o.Clock = time.Now
	}
	return &PRLister{opts: o, entries: map[string]prEntry{}}
}

// Summary is root's open pull requests: "pending" the first time, then the
// listing that call stored.
func (l *PRLister) Summary(root string, orch bool) workspace.PRSummary {
	l.mu.Lock()
	e, ok := l.entries[root]
	l.mu.Unlock()
	if ok {
		open := make([]workspace.OpenPR, 0, len(e.list.PRs))
		for _, p := range e.list.PRs {
			open = append(open, workspace.OpenPR{Number: p.Number, URL: p.URL, Title: p.Title, Branch: p.Branch})
		}
		return workspace.PRSummary{
			State:     "ok",
			Provider:  "github",
			ReadAt:    e.readAt.UTC().Format(time.RFC3339),
			Open:      open,
			Truncated: e.list.Truncated,
		}
	}
	// First call for the root: answer pending, then list it for the next.
	if l.opts.List != nil {
		list, _ := l.opts.List(context.Background(), root, vcs.Config{Provider: "github"}, l.opts.Env)
		l.mu.Lock()
		l.entries[root] = prEntry{list: list, readAt: l.opts.Clock()}
		l.mu.Unlock()
	}
	return workspace.PRSummary{State: "pending", Open: []workspace.OpenPR{}}
}
