package remote

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The Orch part of a remote server (arch 002, C10, D16): HTTP carries one
// dashboard request to the server's daemon over orch.http, where the
// portfolio handler serves it in process with orch.db opened there (NFR-6).
// No port is opened on either side (NFR-2). A method the client does not fill
// answers remote.protocol from the embedded unfilled.

// orchHTTPDeadline bounds one orch.http call (C10): past it the client sends
// $/cancel and the call fails with remote.timeout.
const orchHTTPDeadline = 30 * time.Second

// orch is the Orch of a remote server over its Client's connection.
type orch struct {
	unfilled
	c *Client
}

var _ workspace.Orch = orch{}

func newOrch(c *Client) orch { return orch{unfilled: unfilled{"orch"}, c: c} }

// linkOrch is a Link's Orch: each call goes to the connection of the moment,
// or answers remote.offline while there is none. A call in flight when the
// connection goes fails; the next finds the new one.
type linkOrch struct {
	unfilled
	l *Link
}

var _ workspace.Orch = linkOrch{}

// HTTP is the connection's orch.http, or remote.offline.
func (o linkOrch) HTTP(ctx context.Context, r workspace.HTTPRequest) (workspace.HTTPResponse, error) {
	cl, err := o.l.client()
	if err != nil {
		return workspace.HTTPResponse{}, err
	}
	return newOrch(cl).HTTP(ctx, r)
}

// errTooLarge is remote.too_large {cap} for an orch.http body past
// workspace.MaxHTTPBody, the daemon's refusal said on this side before
// anything is sent (or after a body over the cap arrived).
func errTooLarge(what string) error {
	return workspace.NewCoded("remote.too_large", what+" is at most 8 MiB",
		"cap", strconv.Itoa(workspace.MaxHTTPBody))
}

// HTTP sends r to the daemon (orch.http) and returns its answer. A body
// past workspace.MaxHTTPBody is refused with remote.too_large either way:
// a request's before it is sent, a response's when it arrives.
func (o orch) HTTP(ctx context.Context, r workspace.HTTPRequest) (workspace.HTTPResponse, error) {
	if len(r.Body) > workspace.MaxHTTPBody {
		return workspace.HTTPResponse{}, errTooLarge("a request's body")
	}
	var resp workspace.HTTPResponse
	if err := o.c.callWithin(ctx, orchHTTPDeadline, wire.MethodOrchHTTP, r, &resp); err != nil {
		return workspace.HTTPResponse{}, err
	}
	if len(resp.Body) > workspace.MaxHTTPBody {
		return workspace.HTTPResponse{}, errTooLarge("a response's body")
	}
	resp.Body = qualifyRootFields(o.c.server, resp.Body)
	return resp, nil
}

// errBeforeRecipes is err, or init.recipe_unsupported when the daemon has no
// such method.
func errBeforeRecipes(err error) error {
	var rerr *wire.Error
	if errors.As(err, &rerr) && rerr.Code == wire.CodeMethodNotFound {
		return workspace.NewCoded("init.recipe_unsupported", "the orch of this server is too old for recipes: upgrade it")
	}
	return err
}

func (o orch) RecipeModels(ctx context.Context) (workspace.RecipeModels, error) {
	var got workspace.RecipeModels
	if err := o.c.conn.Call(ctx, wire.MethodOrchRecipeModels, nil, &got); err != nil {
		return workspace.RecipeModels{}, errBeforeRecipes(err)
	}
	return got, nil
}

func (o orch) InitWithRecipe(ctx context.Context, root string, opts workspace.RecipeOptions) (string, error) {
	params := struct {
		Root string `json:"root"`
		workspace.RecipeOptions
	}{root, opts}
	var got struct {
		Output string `json:"output"`
	}
	if err := o.c.conn.Call(ctx, wire.MethodOrchInitRecipe, params, &got); err != nil {
		return "", errBeforeRecipes(err)
	}
	return got.Output, nil
}

func (o linkOrch) RecipeModels(ctx context.Context) (workspace.RecipeModels, error) {
	cl, err := o.l.client()
	if err != nil {
		return workspace.RecipeModels{}, err
	}
	return newOrch(cl).RecipeModels(ctx)
}

func (o linkOrch) InitWithRecipe(ctx context.Context, root string, opts workspace.RecipeOptions) (string, error) {
	cl, err := o.l.client()
	if err != nil {
		return "", err
	}
	return newOrch(cl).InitWithRecipe(ctx, root, opts)
}

// Init is `orch init` by the server's orch (orch.init). A daemon without the
// method answers remote.protocol.
func (o orch) Init(ctx context.Context, root string) (string, error) {
	params := struct {
		Root string `json:"root"`
	}{root}
	var got struct {
		Output string `json:"output"`
	}
	if err := o.c.conn.Call(ctx, wire.MethodOrchInit, params, &got); err != nil {
		var rerr *wire.Error
		if errors.As(err, &rerr) && rerr.Code == wire.CodeMethodNotFound {
			return "", o.unfilled.Err()
		}
		return "", err
	}
	return got.Output, nil
}

func (o linkOrch) Init(ctx context.Context, root string) (string, error) {
	cl, err := o.l.client()
	if err != nil {
		return "", err
	}
	return newOrch(cl).Init(ctx, root)
}
