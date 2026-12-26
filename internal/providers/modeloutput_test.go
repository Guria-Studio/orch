package providers

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModelOutput(t *testing.T) {
	for line, want := range map[string]bool{
		`{"type":"system","subtype":"init"}`: false,
		`{"type":"assistant","message":{"role":"assistant","content":[{"type":"thinking","thinking":"hm"}]}}`: true,
		`{"type":"session","id":"x"}`: false,
		`{"type":"message_start","message":{"role":"user","content":[{"type":"text","text":"TASK_ID=F0"}]}}`: false,
		`{"type":"message_end","message":{"role":"user","content":[{"type":"text","text":"TASK_ID=F0"}]}}`:   false,
		`{"type":"message_start","message":{"role":"assistant","content":[]}}`:                               false,
		`{"type":"message_end","message":{"role":"assistant","content":[],"stopReason":"error"}}`:            false,
		`{"type":"message_update","assistantMessageEvent":{"type":"thinking_delta"}}`:                        true,
		`{"type":"message_end","message":{"role":"assistant","content":[{"type":"text","text":"done"}]}}`:    true,
		`{"type":"tool_execution_start","toolName":"bash","args":{"command":"make"}}`:                        true,
		`{"type":"thread.started","thread_id":"x"}`:                                                          false,
		`{"type":"turn.started"}`: false,
		`{"type":"item.completed","item":{"type":"reasoning","text":"hm"}}`: true,
		`{"type":"item.completed","item":{"type":"error","message":"no"}}`:  false,
		`{"type":"step_start"}`:                                            false,
		`{"type":"text","part":{"text":"hello"}}`:                          true,
		`{"type":"init","model":"x"}`:                                      false,
		`{"type":"message","role":"user","content":"Count"}`:               false,
		`{"type":"message","role":"assistant","content":"1","delta":true}`: true,
		`Warning: no key`:                                                  false,
	} {
		if got := ModelOutput([]byte(line)); got != want {
			t.Errorf("ModelOutput(%s) = %v, want %v", line, got, want)
		}
	}
}

// Every real capture, by how many of its lines hold model output. One not
// listed holds none: an error, a start-up, or a CLI that writes one object at
// the end, which ModelOutput does not read (agy, gemini without stream-json,
// claude's json).
func TestModelOutputOfTheCaptures(t *testing.T) {
	want := map[string]int{
		"acp/opencode-2.4.3-ok.jsonl":             3,
		"claude/2.1.301/stream-success.jsonl":     3,
		"claude/2.1.301/tool-errors.jsonl":        3,
		"codex/0.154.0/reasoning.jsonl":           1,
		"codex/0.154.0/success.jsonl":             1,
		"codex/0.154.0/tier-not-advertised.jsonl": 1,
		"codex/0.154.0/tool-errors.jsonl":         6,
		"codex/0.154.0/tools.jsonl":               6,
		"codex/0.154.0/truncated.jsonl":           1,
		"gemini/0.59.0/stream-success.jsonl":      8,
		"muse/1.4.12/sandbox-denied.jsonl":        1,
		"muse/1.4.12/success.jsonl":               2,
		"opencode/1.18.30/success.json":           1,
		"opencode/1.18.32/tool-errors.json":       3,
		"opencode/1.18.32/tools.json":             3,
		"opencode/synthetic/no-usage.json":        1,
		"pi/0.73.1/success.jsonl":                 7,
	}
	seen := 0
	err := filepath.WalkDir("testdata", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasSuffix(path, ".md") {
			return err
		}
		raw, err := os.ReadFile(path) // #nosec G304 -- this package's testdata
		if err != nil {
			return err
		}
		got := 0
		for _, line := range strings.Split(string(raw), "\n") {
			if ModelOutput([]byte(line)) {
				got++
			}
		}
		name := filepath.ToSlash(strings.TrimPrefix(path, "testdata"+string(filepath.Separator)))
		if _, ok := want[name]; ok {
			seen++
		}
		if got != want[name] {
			t.Errorf("%s: %d lines of model output, want %d", name, got, want[name])
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != len(want) {
		t.Errorf("%d of %d listed captures found", seen, len(want))
	}
}
