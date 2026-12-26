package remote

import (
	"context"
	"encoding/json"
	"net"
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// wireClient is a client of a daemon that has only the methods a test gives it.
func wireClient(t *testing.T) (*Client, *wire.Conn) {
	t.Helper()
	a, b := net.Pipe()
	daemon := wire.NewConn(b, wire.Daemon)
	c := New(wire.NewConn(a, wire.Client), "a0a0a0a0")
	t.Cleanup(func() {
		_ = c.Close()
		_ = daemon.Close()
	})
	return c, daemon
}

// F31.1.T4: the recipe methods over the wire.
func TestInitRecipeRoundTrip(t *testing.T) {
	c, daemon := wireClient(t)
	var sent json.RawMessage
	daemon.Handle(wire.MethodOrchRecipeModels, func(context.Context, json.RawMessage) (any, error) {
		return workspace.RecipeModels{Opencode: []string{"openrouter/a/b"}, Errors: []string{}}, nil
	})
	daemon.Handle(wire.MethodOrchInitRecipe, func(_ context.Context, p json.RawMessage) (any, error) {
		sent = p
		return map[string]string{"output": "done"}, nil
	})

	models, err := c.Orch().RecipeModels(ctxT(t))
	if err != nil || !reflect.DeepEqual(models.Opencode, []string{"openrouter/a/b"}) {
		t.Fatalf("models = %+v, %v", models, err)
	}
	out, err := c.Orch().InitWithRecipe(ctxT(t), "/srv/app", workspace.RecipeOptions{Recipe: "own", Exec: "mine/a", OCRProvider: "lab"})
	if err != nil || out != "done" {
		t.Fatalf("init = %q, %v", out, err)
	}
	var got map[string]string
	if err := json.Unmarshal(sent, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"root": "/srv/app", "recipe": "own", "exec": "mine/a", "review": "", "ocrProvider": "lab", "workBranch": ""}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v", got)
	}
}

// A daemon from before the recipes has neither method.
func TestInitRecipeOfAnOlderServer(t *testing.T) {
	c, _ := wireClient(t)
	_, err := c.Orch().RecipeModels(ctxT(t))
	if code, _ := workspace.CodeOf(err); code != "init.recipe_unsupported" {
		t.Errorf("models: %v", err)
	}
	_, err = c.Orch().InitWithRecipe(ctxT(t), "/srv/app", workspace.RecipeOptions{Recipe: "simple"})
	if code, _ := workspace.CodeOf(err); code != "init.recipe_unsupported" {
		t.Errorf("init: %v", err)
	}
}

// Plain init reaches the server too: with no recipe chosen, a remote folder is
// initialized by its server's orch.
func TestInitOnAServer(t *testing.T) {
	c, daemon := wireClient(t)
	var sent json.RawMessage
	daemon.Handle(wire.MethodOrchInit, func(_ context.Context, p json.RawMessage) (any, error) {
		sent = p
		return map[string]string{"output": "done"}, nil
	})
	out, err := c.Orch().Init(ctxT(t), "/srv/app")
	if err != nil || out != "done" || string(sent) != `{"root":"/srv/app"}` {
		t.Errorf("init = %q, %v; sent %s", out, err, sent)
	}

	old, _ := wireClient(t)
	_, err = old.Orch().Init(ctxT(t), "/srv/app")
	if code, _ := workspace.CodeOf(err); code != "remote.protocol" {
		t.Errorf("a server without orch.init: %v", err)
	}
}
