package providers

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func piFixture(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "pi", rel)) // #nosec G304 -- the package's own fixtures
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestPiArgv(t *testing.T) {
	low := "low"
	argv := PiProvider{}.Argv(Request{Route: model.RouteEntry{Backend: model.BackendPi, CLIModel: "anthropic/claude-haiku-4-5", Effort: &low}})
	want := []string{"pi", "--mode", "json", "--no-extensions", "--model", "anthropic/claude-haiku-4-5", "--thinking", "low"}
	if !slices.Equal(argv, want) {
		t.Errorf("argv = %q, want %q", argv, want)
	}
	if got := (PiProvider{}).Argv(Request{Route: model.RouteEntry{CLIModel: "m"}}); slices.Contains(got, "--thinking") {
		t.Errorf("no effort, argv = %q: want pi's own default", got)
	}
	if (PiProvider{}).PromptDelivery() != PromptStdin {
		t.Error("pi reads its prompt on stdin in print mode")
	}
}

// The verdict is the last assistant message: pi retries on its own, so an
// earlier error can be followed by a success. Tokens are summed over
// assistant message_end events only — message_update repeats the message. A
// real sample task dispatched by orch to openai/gpt-5.4-nano through a custom
// OpenAI-compatible provider, which prices nothing: cost stays 0 for
// pricing.yaml to estimate.
func TestPiParseSuccess(t *testing.T) {
	r := PiProvider{}.Parse(0, piFixture(t, "0.73.1/success.jsonl"))
	if !r.Success || r.ErrorMessage != "" {
		t.Fatalf("result = %+v, want success", r)
	}
	if r.Text == "" {
		t.Error("no final text")
	}
	if r.TokensIn == 0 || r.TokensOut == 0 || r.CacheReadTokens == 0 {
		t.Errorf("tokens in/out/cached = %d/%d/%d, want all counted", r.TokensIn, r.TokensOut, r.CacheReadTokens)
	}
	if r.SessionID == "" {
		t.Error("session id not read from the session line")
	}
}

// In JSON mode pi exits 0 when the model fails (pi 0.73.1, measured): the
// last assistant message's stopReason says so. A real run with a rejected
// Anthropic key, dispatched by orch.
func TestPiParseModelErrorExitsZero(t *testing.T) {
	r := PiProvider{}.Parse(0, piFixture(t, "0.73.1/auth-error.jsonl"))
	if r.Success || !strings.Contains(r.ErrorMessage, "authentication_error") {
		t.Errorf("result = %+v, want a failure carrying the provider's error", r)
	}
	if r.SessionID == "" {
		t.Error("session id not read from the session line")
	}
}

// pi 0.73.1 with no key for the model: the session line, then the reason on
// stderr, exit 1.
func TestPiParseNoAPIKey(t *testing.T) {
	r := PiProvider{}.Parse(1, piFixture(t, "0.73.1/no-api-key.log"))
	if r.Success || !strings.Contains(r.ErrorMessage, "No API key found for anthropic") {
		t.Errorf("result = %+v, want the missing key named", r)
	}
	if r := (PiProvider{}).Parse(0, nil); r.Success || r.ErrorMessage == "" {
		t.Errorf("no output = %+v, want a failure", r)
	}
}

// `pi --list-models` prints a table, on stderr when stdin is not a terminal:
// provider and model columns make the `provider/model` --model takes.
func TestPiModels(t *testing.T) {
	var p ModelLister = PiProvider{}
	// Review of #637: pi builds its runtime, project extensions included,
	// before it lists models, and discovery runs in the project directory
	// outside any sandbox: a .pi/extensions file would run during init.
	// Checked against pi 0.73.1: a probe extension ran without these flags,
	// and did not with them.
	if !slices.Equal(p.ModelsArgv(), []string{"pi", "--list-models", "--no-extensions", "--offline"}) {
		t.Errorf("argv = %q", p.ModelsArgv())
	}
	if _, ok := p.(StderrModelLister); !ok {
		t.Error("pi's model list is on stderr; the lister must say so")
	}
	ids := p.ParseModels(piFixture(t, "0.73.1/list-models.txt"))
	if len(ids) != 23 || ids[0] != "anthropic/claude-3-5-haiku-20241022" {
		t.Errorf("ids = %d, first %q; want 23 from anthropic/claude-3-5-haiku-20241022", len(ids), ids[:1])
	}
	if got := p.ParseModels([]byte("No models available. Use /login to log into a provider\n")); len(got) != 0 {
		t.Errorf("no models = %q", got)
	}
}

func TestPiIsRegistered(t *testing.T) {
	p, err := Get(model.BackendPi)
	if err != nil || p.Name() != model.BackendPi {
		t.Fatalf("Get(pi) = %v, %v", p, err)
	}
	if d := (PiProvider{}).Distribution(); d.NPM != "@mariozechner/pi-coding-agent" {
		t.Errorf("distribution = %+v", d)
	}
	if !slices.Contains(HeadlessEnv(model.BackendPi), "PI_OFFLINE=1") {
		t.Error("pi's startup update checks and telemetry are not turned off")
	}
}

func TestPiContexts(t *testing.T) {
	got := PiContexts(piFixture(t, "0.73.1/list-models.txt"))
	if got["anthropic/claude-haiku-4-5"] != "200K" {
		t.Errorf("context = %q", got["anthropic/claude-haiku-4-5"])
	}
	if _, header := got["provider/model"]; header || len(got) != len(PiProvider{}.ParseModels(piFixture(t, "0.73.1/list-models.txt"))) {
		t.Errorf("%d rows", len(got))
	}
}
