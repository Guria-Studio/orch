package judge

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// A project's config may only lower the limits; raising them is in the
// person's own file, within orch's maximums.
func TestProjectLimitsOnlyLower(t *testing.T) {
	std := Limits{ContextTokens: 11_000, TimeoutS: 20, MaxRequests: 4}
	for name, c := range map[string]struct {
		own           string
		project, want Limits
	}{
		"nothing":              {"", Limits{}, std},
		"the packaged config":  {"", Limits{TimeoutS: 20, MaxRequests: 4}, std},
		"a project raises":     {"", Limits{ContextTokens: 250_000, TimeoutS: 120, MaxRequests: 16}, std},
		"a project lowers":     {"", Limits{ContextTokens: 2000, TimeoutS: 5, MaxRequests: 1}, Limits{2000, 5, 1}},
		"the person raises":    {`{"context_tokens":100000,"timeout_s":60,"max_requests":8}`, Limits{TimeoutS: 20, MaxRequests: 4}, Limits{100_000, 60, 8}},
		"and a project lowers": {`{"timeout_s":60,"max_requests":8}`, Limits{TimeoutS: 10, MaxRequests: 2}, Limits{11_000, 10, 2}},
		"over the maximums":    {`{"context_tokens":9000000,"timeout_s":9000,"max_requests":900}`, Limits{}, Limits{MaxContextTokens, MaxTimeoutS, MaxMaxRequests}},
		"nonsense":             {`{"context_tokens":-1,"timeout_s":"x","max_requests":0}`, Limits{}, std},
	} {
		home := t.TempDir()
		t.Setenv("HOME", home)
		dir := filepath.Join(home, ".orch")
		t.Setenv(TestDirEnv, dir)
		if c.own != "" {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "judge.json"), []byte(`{"limits":`+c.own+`}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		now, err := Resolve(context.Background(), t.TempDir(), "openrouter", "typesafe/jev-1.16")
		if err != nil {
			t.Fatal(err)
		}
		if got := now.Limits(c.project); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}
