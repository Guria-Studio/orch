package judge

import "fmt"

// How much of the judge one attempt may use. A project's config travels with
// its repository, so it may only lower these; raising them is the person's, in
// their own file: {"limits":{"context_tokens":…,"timeout_s":…,"max_requests":…}}.

const (
	DefaultTimeoutS    = 20
	DefaultMaxRequests = 4

	MaxContextTokens = 250_000
	MaxTimeoutS      = 120
	MaxMaxRequests   = 16
)

// Limits are one request's room in tokens, the seconds it has and how many
// requests an attempt may send.
type Limits struct{ ContextTokens, TimeoutS, MaxRequests int }

func (l Limits) String() string {
	return fmt.Sprintf("%d requests an attempt, %ds, %d tokens each", l.MaxRequests, l.TimeoutS, l.ContextTokens)
}

// limits is what the person's file sets; 0 where it sets nothing.
func (p Person) limits() Limits {
	e, _ := p.raw["limits"].(map[string]any)
	number := func(key string, most int) int {
		n, _ := e[key].(float64)
		if !(n >= 1) {
			return 0
		}
		return int(min(n, float64(most)))
	}
	return Limits{number("context_tokens", MaxContextTokens), number("timeout_s", MaxTimeoutS), number("max_requests", MaxMaxRequests)}
}

// Limits are the ones in use: the person's own or the defaults, lowered by
// what project asks below the defaults. A project's higher number counts for
// nothing.
func (c Current) Limits(project Limits) Limits {
	room := Room(c.Choice.Destination, c.Choice.Model, 0)
	out := Limits{room, DefaultTimeoutS, DefaultMaxRequests}
	if c.own.ContextTokens > 0 {
		out.ContextTokens = Room(c.Choice.Destination, c.Choice.Model, c.own.ContextTokens)
	}
	if c.own.TimeoutS > 0 {
		out.TimeoutS = c.own.TimeoutS
	}
	if c.own.MaxRequests > 0 {
		out.MaxRequests = c.own.MaxRequests
	}
	lower := func(have *int, asked, standard int) {
		if asked > 0 && asked < standard {
			*have = min(*have, asked)
		}
	}
	lower(&out.ContextTokens, project.ContextTokens, room)
	lower(&out.TimeoutS, project.TimeoutS, DefaultTimeoutS)
	lower(&out.MaxRequests, project.MaxRequests, DefaultMaxRequests)
	return out
}
