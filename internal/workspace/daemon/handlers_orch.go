package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"runtime/debug"
	"slices"
	"sync"

	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The daemon's portfolio and orch.http (arch 002, C4 *Portfolio*, C10).
//
// The portfolio is what `orch dashboard --portfolio` serves, operator actions
// on, over the folders of the registry: the cli injects it
// (Options.Portfolio = cli.PortfolioHandler), so this package does not import
// cli. It is opened when the daemon starts and reopened whenever folders.sync
// changes the admitted set, as the desktop's Projects.Add does. orch.db is
// opened here, on the project's machine, and nowhere else (NFR-6); orch.http
// serves it in process, with no listener (NFR-2).

// PortfolioFunc opens the portfolio of folders; closeAll releases what it
// opened. cli.PortfolioHandler is the real one.
type PortfolioFunc func(ctx context.Context, folders []string, warn func(format string, args ...any)) (h http.Handler, closeAll func(), err error)

// portfolio holds the open portfolio and the folders it was opened over.
type portfolio struct {
	open PortfolioFunc // nil serves no project
	logf func(format string, args ...any)

	change sync.Mutex // one reopen at a time

	mu       sync.RWMutex
	folders  []string
	h        http.Handler
	closeAll func()
	err      error
	opened   bool // folders is what h was opened over (the first reopen always opens)
}

// get is the handler orch.http serves, or the reason there is none.
func (p *portfolio) get() (http.Handler, error) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.h, p.err
}

// reopen opens the portfolio of folders, unless it is already open over
// them, and releases the one served before. A folder set that opens nothing
// serves no project, and the error is what orch.http then answers (and the
// log says).
func (p *portfolio) reopen(folders []string) { p.reload(folders, false) }

// reload is reopen, and with force it opens even over the same folders: a
// folder that became an orch project (orch.init) is the same path, a
// different portfolio.
func (p *portfolio) reload(folders []string, force bool) {
	if p.open == nil {
		return
	}
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.RLock()
	same := !force && p.opened && slices.Equal(p.folders, folders)
	p.mu.RUnlock()
	if same {
		return
	}
	var (
		h        http.Handler
		closeAll func()
		err      error
	)
	if len(folders) > 0 {
		// Background: the portfolio outlives the folders.sync that opened it.
		h, closeAll, err = p.openSafely(context.Background(), slices.Clone(folders))
		if err != nil {
			p.logf("portfolio over %d folder(s): %v (orch.http serves no project)", len(folders), err)
			h, closeAll = nil, nil
		}
	}
	p.mu.Lock()
	old := p.closeAll
	p.folders, p.h, p.closeAll, p.err, p.opened = slices.Clone(folders), h, closeAll, err, true
	p.mu.Unlock()
	if old != nil {
		old()
	}
}

// openSafely is open with a panic made its error. The registry holds the
// folders before they are opened, and every start of the daemon opens them: a
// panic let through would keep it from starting again, for every Mac.
func (p *portfolio) openSafely(ctx context.Context, folders []string) (h http.Handler, closeAll func(), err error) {
	defer func() {
		if r := recover(); r != nil {
			capture.Panic(r)
			p.logf("opening the portfolio panicked: %v\n%s", r, debug.Stack())
			h, closeAll, err = nil, nil, fmt.Errorf("opening the projects panicked: %v", r)
		}
	}()
	return p.open(ctx, folders, p.logf)
}

// close releases the portfolio's databases; orch.http then serves no project.
func (p *portfolio) close() {
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	old := p.closeAll
	p.folders, p.h, p.closeAll, p.err, p.opened = nil, nil, nil, nil, false
	p.mu.Unlock()
	if old != nil {
		old()
	}
}

// orchHandlers are orch.http and the orch.init stub.
func (c *conn) orchHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodOrchHTTP: c.orchHTTP,
		wire.MethodOrchInit: c.orchInit,

		wire.MethodOrchRecipeModels: c.orchRecipeModels,
		wire.MethodOrchInitRecipe:   c.orchInitRecipe,
	}
}

// orchHTTP serves one dashboard request with the portfolio (orch.http).
func (c *conn) orchHTTP(ctx context.Context, params json.RawMessage) (any, error) {
	var r workspace.HTTPRequest
	if err := decode(params, &r); err != nil {
		return nil, err
	}
	return c.d.host.Orch().HTTP(ctx, r)
}

type orchInitParams struct {
	Root string `json:"root"`
}

// orchInitResult is what orch.init answers: what `orch init` printed.
type orchInitResult struct {
	Output string `json:"output"`
}

// orchInit is `orch init` in an added folder (orch.init), run by the host's
// Orch (which admits the folder), then the portfolio reopened over the same
// folders so the new project shows in it.
func (c *conn) orchInit(ctx context.Context, params json.RawMessage) (any, error) {
	var p orchInitParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	out, err := c.d.host.Orch().Init(ctx, p.Root)
	if err != nil {
		return nil, err
	}
	c.d.portfolio.reload(c.d.folders.union(), true)
	return orchInitResult{Output: out}, nil
}

// orchRecipeModels is `orch recipe models` on this host.
func (c *conn) orchRecipeModels(ctx context.Context, _ json.RawMessage) (any, error) {
	return c.d.host.Orch().RecipeModels(ctx)
}

// orchInitRecipe is orch.init with a recipe.
func (c *conn) orchInitRecipe(ctx context.Context, params json.RawMessage) (any, error) {
	var p struct {
		orchInitParams
		workspace.RecipeOptions
	}
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	out, err := c.d.host.Orch().InitWithRecipe(ctx, p.Root, p.RecipeOptions)
	if err != nil {
		return nil, err
	}
	c.d.portfolio.reload(c.d.folders.union(), true)
	return orchInitResult{Output: out}, nil
}
