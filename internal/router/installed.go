package router

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// BackendPreference is every backend, in the order a route is picked in when several backends
// are installed: the CLIs most people have first.
var BackendPreference = []model.Backend{
	model.BackendClaude, model.BackendCodex, model.BackendGemini, model.BackendOpencode, model.BackendAgy,
	model.BackendMuse, model.BackendPi,
}

// OnPath reports whether a backend's CLI is on PATH; each backend's binary
// has the backend's name.
//
// acp is orch's own bridge (`orch acp run`), so it is always there; the
// agent it runs is resolved at dispatch.
func OnPath(b model.Backend) bool {
	if b == model.BackendACP {
		return true
	}
	_, err := exec.LookPath(string(b))
	return err == nil
}

// ForTier is the route key of tier whose backend installed accepts — by
// BackendPreference, then by key — or "" when no installed backend has a
// route of that tier (#377).
func (r Router) ForTier(tier model.Tier, installed func(model.Backend) bool) string {
	keys := r.Keys()
	for _, b := range BackendPreference {
		if !installed(b) {
			continue
		}
		for _, k := range keys {
			if e := r[k]; e.Tier == tier && e.Backend == b {
				return k
			}
		}
	}
	return ""
}

type envKey struct{}

// WithEnv carries the environment a run would get, for who looks programs up
// on its behalf from a process with another one: a server's daemon has a short
// PATH and its runs the login shell's.
func WithEnv(ctx context.Context, env []string) context.Context {
	return context.WithValue(ctx, envKey{}, env)
}

// EnvFrom is WithEnv's environment, nil for this process's own.
func EnvFrom(ctx context.Context) []string {
	env, _ := ctx.Value(envKey{}).([]string)
	return env
}

// LookPath is exec.LookPath in ctx's environment.
func LookPath(ctx context.Context, name string) (string, error) {
	env := EnvFrom(ctx)
	if env == nil || strings.ContainsRune(name, filepath.Separator) {
		return exec.LookPath(name)
	}
	path := ""
	for _, kv := range env {
		if v, ok := strings.CutPrefix(kv, "PATH="); ok {
			path = v
		}
	}
	for _, dir := range filepath.SplitList(path) {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); filepath.IsAbs(dir) && err == nil && info.Mode().IsRegular() && info.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", &exec.Error{Name: name, Err: exec.ErrNotFound}
}

// OnPathIn is OnPath in ctx's environment.
func OnPathIn(ctx context.Context, b model.Backend) bool {
	if b == model.BackendACP {
		return true
	}
	_, err := LookPath(ctx, string(b))
	return err == nil
}
