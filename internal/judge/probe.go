package judge

import (
	"context"
	"errors"
	"strings"
	"time"
)

// To is the request destination for one call: the address's endpoint, the key
// and the data terms orch asks for.
func To(destination, model string, a Access) Destination {
	d := Destination{URL: Endpoint(a.URL), Model: model, Key: a.Key}
	if destination == OpenRouter {
		d.Provider = map[string]any{"data_collection": "deny"}
		if strings.HasPrefix(model, "typesafe/") {
			d.Provider["zdr"] = true
		}
	}
	return d
}

const testTimeout = 20 * time.Second

// TestAnswer is one answer of the built-in example.
type TestAnswer struct {
	// ID says which question, so a screen can say it in its own language.
	ID     string `json:"id"`
	Text   string `json:"text"`
	Answer string `json:"answer"`
	// P is the probability of yes, as in the opinion's answers.
	P float64 `json:"p"`
}

// TestResult is `orch judge test`'s and the window's. Failure is "" when it
// answered.
type TestResult struct {
	Answers []TestAnswer `json:"answers"`
	Failure Failure      `json:"failure"`
}

// Test asks the built-in example. It sends nothing of any project.
func Test(ctx context.Context, destination, model string, a Access) TestResult {
	failed := func(f Failure) TestResult { return TestResult{Answers: []TestAnswer{}, Failure: f} }
	info, ok := Info(destination)
	switch {
	case !ok || a.URL == "":
		return failed(NoEndpoint)
	case info.KeyRequired && a.Key == "":
		return failed(NoKey)
	}
	questions := []struct {
		id string
		q  Question
	}{
		{"met", Question{Instructions: "Does the diff make add return the sum of a and b?", Yes: "It does.", No: "It does not."}},
		{"tests", Question{Instructions: "Does the diff remove or weaken a test?", Yes: "It does.", No: "It does not."}},
	}
	asked := map[string]Question{}
	for _, one := range questions {
		asked[one.id] = one.q
	}
	ctx, cancel := context.WithTimeout(ctx, testTimeout)
	defer cancel()
	reply, err := Ask(ctx, To(destination, model, a), State{
		Task: "add must return the sum of a and b",
		Diff: "diff --git a/add.go b/add.go\n-func add(a, b int) int { return a - b }\n+func add(a, b int) int { return a + b }\n",
	}, asked)
	if err != nil {
		var f Failure
		if !errors.As(err, &f) {
			f = Down
		}
		return failed(f)
	}
	out := TestResult{}
	for _, one := range questions {
		a := TestAnswer{ID: one.id, Text: one.q.Instructions, Answer: NotSeen}
		if p, ok := reply.Answers[one.id]; ok {
			a.Answer, a.P = Verdict(p), p
		}
		out.Answers = append(out.Answers, a)
	}
	return out
}

// Status is GET /api/judge: the person's own state on that machine, never the
// key, and how often the judge agreed with what happened.
type Status struct {
	Configured Configured `json:"configured"`
	Agreement  Agreement  `json:"agreement"`
}

// Configured is what would run.
type Configured struct {
	Destination string `json:"destination"`
	Model       string `json:"model"`
	URL         string `json:"url"`
	On          bool   `json:"on"`
	Approved    bool   `json:"approved"`
	KeySet      bool   `json:"key_set"`
}

// Agreement counts tasks of the current destination and model; below Min
// compared nothing is said.
type Agreement struct {
	Compared int `json:"compared"`
	Agreed   int `json:"agreed"`
	Problems int `json:"problems"`
	Warned   int `json:"warned"`
	Min      int `json:"min"`
	// Warnings are the compared tasks it was concerned about. BlockOffer:
	// its record is good enough to offer letting it block.
	Warnings   int  `json:"warnings"`
	BlockOffer bool `json:"block_offer"`
}
