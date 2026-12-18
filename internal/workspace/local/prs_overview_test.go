package local

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
)

// NFR-3's acceptance: however many task worktrees a project has, the
// sidebar's overview lists its pull requests at most once a minute.
func TestOverviewOneListingPerFolderPerMinute(t *testing.T) {
	roots, proj, _ := worktreeFixture(t)
	for i := 2; i <= 30; i++ {
		id := fmt.Sprintf("T%d", i)
		gitIn(t, proj, "worktree", "add", "-q", filepath.Join(filepath.Dir(proj), "proj.worktrees", id), "-b", "orch/"+id)
	}
	clock := newFakeClock()
	start := clock.now()
	var (
		mu    sync.Mutex
		times []time.Duration
	)
	lister := NewPRLister(PRListerOptions{Clock: clock.now, List: func(context.Context, string, vcs.Config, []string) (vcs.PRList, error) {
		mu.Lock()
		times = append(times, clock.now().Sub(start))
		mu.Unlock()
		return vcs.PRList{}, nil
	}})
	files := NewFiles(Options{Roots: roots, PRs: lister})

	for s := 0; s < 120; s++ {
		got, err := files.Overview(context.Background(), []string{proj})
		if err != nil {
			t.Fatal(err)
		}
		if s == 0 && len(got[0].Worktrees) != 30 {
			t.Fatalf("overview has %d worktrees; want 30", len(got[0].Worktrees))
		}
		lister.wait()
		clock.advance(time.Second)
	}

	if len(times) != 2 || times[0] != 0 || times[1] != PRMinInterval {
		t.Fatalf("listings at %v; want exactly two, at 0s and 60s", times)
	}
	for i := 1; i < len(times); i++ {
		if times[i]-times[i-1] < PRMinInterval {
			t.Errorf("listings at %v and %v are closer than %v", times[i-1], times[i], PRMinInterval)
		}
	}
}
