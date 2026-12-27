package judge

// The destinations: the one table the engine, the CLI and the window read.

import "strings"

// The destinations.
const (
	OpenRouter = "openrouter"
	TypeSafe   = "typesafe"
	Own        = "own"
	NineRouter = "9router"
)

// Suggestion is a model to offer; Price is "jev", "free" or "" for unknown.
type Suggestion struct {
	ID    string `json:"id"`
	Price string `json:"price,omitempty"`
}

// DestinationInfo is one place the judge can be used.
type DestinationInfo struct {
	ID string `json:"id"`
	// Models are suggestions, the default first: any model may be written.
	Models      []Suggestion `json:"models"`
	KeyRequired bool         `json:"keyRequired"`
	// Address is the fixed one, or the default of an editable one ("" for none).
	Address  string `json:"address"`
	Editable bool   `json:"editable"`
}

// Destinations is the table.
func Destinations() []DestinationInfo {
	jev := func(id string) Suggestion { return Suggestion{ID: id, Price: "jev"} }
	return []DestinationInfo{
		{ID: OpenRouter, KeyRequired: true, Address: "https://openrouter.ai/api/v1/decisions",
			Models: []Suggestion{jev("typesafe/jev-1.16"), {ID: "perplexity/pplx-decider-v1.3:free", Price: "free"}}},
		// Versioned ids: an alias would move under the recorded statistics.
		{ID: TypeSafe, KeyRequired: true, Address: "https://api.typesafe.ai/v1/systemone",
			Models: []Suggestion{jev("jev-1.16.0"), jev("jev-1.14.0")}},
		{ID: Own, Editable: true,
			Models: []Suggestion{{ID: "kev-latest"}, {ID: "clef-flash"}, {ID: "clef"}}},
		{ID: NineRouter, Editable: true, Address: "http://localhost:20128",
			Models: []Suggestion{{ID: "openrouter/typesafe/jev-1.13"}, {ID: "oc/jev-1.13-free"}}},
	}
}

// Info is destination's row; false for one orch does not know.
func Info(destination string) (DestinationInfo, bool) {
	for _, d := range Destinations() {
		if d.ID == destination {
			return d, true
		}
	}
	return DestinationInfo{}, false
}

// DefaultModel is destination's first suggestion, "" for one orch does not know.
func DefaultModel(destination string) string {
	d, ok := Info(destination)
	if !ok {
		return ""
	}
	return d.Models[0].ID
}

// Room is the context_tokens of a request: configured, or when that is 0 what
// is known to hold for the model, with a careful size for one orch does not
// know.
func Room(destination, model string, configured int) int {
	n := configured
	switch {
	case n > 0:
	case strings.Contains(model, "pplx-decider"):
		n = 200_000
	case strings.HasPrefix(model[strings.LastIndex(model, "/")+1:], "jev-"):
		// Above about 32,000 bytes of text OpenRouter runs Jev in long-context
		// mode, slower and less accurate (openrouter.ai/docs/guides/community/jev,
		// read 2026-12-27). 11,000 tokens is 29,700 bytes of a request. Only
		// TypeSafe itself is known to have no such step, up to 32,000 tokens.
		n = 11_000
		if destination == TypeSafe {
			n = 30_000
		}
	default:
		n = 7_000
	}
	// Without its long-context header TypeSafe takes 32k per question.
	if destination == TypeSafe {
		n = min(n, 32_000)
	}
	return n
}
