package guard

import "context"

type gitEnvKey struct{}

type gitEnv struct {
	dir         string
	env, config []string
}

// WithGitEnv is ctx saying that git run in dir takes env, and config's
// settings, each a key and its value.
func WithGitEnv(ctx context.Context, dir string, env, config []string) context.Context {
	return context.WithValue(ctx, gitEnvKey{}, gitEnv{dir, env, config})
}

// EnvFor is env with what ctx says for git run in dir.
func EnvFor(ctx context.Context, dir string, env []string) []string {
	if g, ok := ctx.Value(gitEnvKey{}).(gitEnv); ok && g.dir == dir {
		return ReadOnly(GitConfig(append(env, g.env...), g.config...))
	}
	return env
}
