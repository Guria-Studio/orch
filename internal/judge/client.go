// Package judge asks a decision model closed questions about a finished change
// (ARCH 009). It speaks "System One": state and questions in, the probability
// of yes out. Nothing it gets back is text, run or given to an agent.
package judge

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// maxReply is the most of an answer that is read.
const maxReply = 1 << 20

// The thresholds of an answer: the probability of yes.
const (
	yesFrom = 0.8
	noUpTo  = 0.2
)

// Key is an API key. It prints, logs and encodes as "[key]".
type Key string

const hidden = "[key]"

// String keeps the key out of anything printed.
func (Key) String() string { return hidden }

// GoString keeps it out of %#v.
func (Key) GoString() string { return hidden }

// MarshalText keeps it out of JSON and of logs.
func (Key) MarshalText() ([]byte, error) { return []byte(hidden), nil }

// Destination is who is asked.
type Destination struct {
	URL, Model string
	Key        Key
	// Provider is OpenRouter's routing preferences, nil elsewhere.
	Provider map[string]any
}

// State is what the questions are about.
type State struct {
	Task string `json:"task"`
	Diff string `json:"diff"`
}

// Question is one yes or no question.
type Question struct{ Instructions, Yes, No string }

// Reply is what came back.
type Reply struct {
	Answers     map[string]float64
	InputTokens int
	CostUSD     float64
	// CostReported says the answer named a cost; nothing is estimated.
	CostReported bool
	// Model is the model the answer names, "" when it names none that can be
	// shown as it is.
	Model string
}

// Failure is why there is no answer.
type Failure string

func (f Failure) Error() string { return string(f) }

// The reasons for no answer.
const (
	NotApproved  Failure = "not approved"
	NoKey        Failure = "no key"
	BadAddress   Failure = "address not allowed"
	HoldsSecret  Failure = "the change holds a secret"
	WroteTheTask Failure = "the judge model wrote this task"
	TimedOut     Failure = "timed out"
	RefusedKey   Failure = "refused the key"
	OverQuota    Failure = "over its quota or budget"
	NoEndpoint   Failure = "no endpoint for this model"
	Down         Failure = "service down"
	Nonsense     Failure = "answered nonsense"
	NoQuestions  Failure = "this model does not answer questions"
	NothingToAsk Failure = "nothing to ask"
)

// The answers.
const (
	Yes     = "yes"
	No      = "no"
	Unsure  = "unsure"
	NotSeen = "not_seen"
)

// Verdict is p as an answer.
func Verdict(p float64) string {
	switch {
	case p >= yesFrom:
		return Yes
	case p <= noUpTo:
		return No
	}
	return Unsure
}

// loopbackOnly dials "localhost" at the loopback addresses, whatever DNS or
// /etc/hosts says of the name: plain http and the key go there.
//
// dial is the network under it.
var dial = (&net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}).DialContext

func loopbackOnly(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || !strings.EqualFold(host, "localhost") {
		return dial(ctx, network, address)
	}
	conn, err := dial(ctx, network, net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		if six, errSix := dial(ctx, network, net.JoinHostPort("::1", port)); errSix == nil {
			return six, nil
		}
	}
	return conn, err
}

// client follows no redirect: what is sent goes to the address that was
// approved and nowhere else. Plain http takes no proxy, which would read the
// key.
var client = &http.Client{
	Transport: guarded{func() *http.Transport {
		t := http.DefaultTransport.(*http.Transport).Clone()
		t.DialContext = loopbackOnly
		t.Proxy = func(r *http.Request) (*url.URL, error) {
			if r.URL.Scheme != "https" {
				return nil, nil
			}
			return http.ProxyFromEnvironment(r)
		}
		return t
	}()},
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

type wireQuestion struct {
	Type         string            `json:"type"`
	Instructions string            `json:"instructions"`
	Criteria     map[string]string `json:"criteria"`
}

// Ask asks d the questions about state, once. The caller's context is how long
// it may take. Every error is a Failure: it holds no key, no address and
// nothing the service said. A Reply that comes with an error has no answers,
// only what it cost.
func Ask(ctx context.Context, d Destination, state State, questions map[string]Question) (Reply, error) {
	// An address saved before the rule, or written by hand.
	if CheckAddress(d.URL) != nil {
		return Reply{}, BadAddress
	}
	wire := make(map[string]wireQuestion, len(questions))
	for id, q := range questions {
		wire[id] = wireQuestion{Type: "noul", Instructions: q.Instructions, Criteria: map[string]string{"true": q.Yes, "false": q.No}}
	}
	body, err := json.Marshal(struct {
		Model     string                  `json:"model"`
		State     State                   `json:"state"`
		Questions map[string]wireQuestion `json:"questions"`
		Provider  map[string]any          `json:"provider,omitempty"`
	}{d.Model, state, wire, d.Provider})
	if err != nil {
		return Reply{}, Down
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.URL, bytes.NewReader(body))
	if err != nil {
		return Reply{}, Down
	}
	req.Header.Set("Content-Type", "application/json")
	if d.Key != "" {
		req.Header.Set("Authorization", "Bearer "+string(d.Key))
	}
	resp, err := client.Do(req) // #nosec G704 -- the fixed OpenRouter address, or the person's own
	if err != nil {
		return Reply{}, unanswered(ctx)
	}
	defer func() { _ = resp.Body.Close() }()
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return Reply{}, rejected(resp.Body)
	case http.StatusUnauthorized, http.StatusForbidden:
		return Reply{}, RefusedKey
	case http.StatusPaymentRequired, http.StatusTooManyRequests:
		return Reply{}, OverQuota
	case http.StatusNotFound:
		return Reply{}, NoEndpoint
	default:
		return Reply{}, Down
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxReply+1))
	if err != nil {
		return Reply{}, unanswered(ctx)
	}
	if len(data) > maxReply {
		return Reply{}, Nonsense
	}
	return read(data, questions)
}

func unanswered(ctx context.Context) Failure {
	if ctx.Err() != nil {
		return TimedOut
	}
	return Down
}

// rejected is why a request was turned down. The service's words are only
// looked at, never repeated: they can quote the request.
func rejected(body io.Reader) Failure {
	var got struct {
		Error json.RawMessage `json:"error"`
	}
	data, err := io.ReadAll(io.LimitReader(body, 64<<10))
	if err != nil || json.Unmarshal(data, &got) != nil {
		return Down
	}
	var message string
	if json.Unmarshal(got.Error, &message) != nil {
		var object struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(got.Error, &object)
		message = object.Message
	}
	message = strings.ToLower(message)
	// A model that takes `fields` asks for them; a router says of a provider
	// without this protocol that it does not support it.
	if strings.Contains(message, "fields") || strings.Contains(message, "does not support system one") {
		return NoQuestions
	}
	return Down
}

// No request costs or counts more than these; a reply that says so is not
// believed.
const (
	MaxCostUSD = 10.0
	MaxTokens  = 1_000_000
)

// modelName is a model id that can be shown as it is.
var modelName = regexp.MustCompile(`^[A-Za-z0-9._:/@-]{1,128}$`)

// read takes from data one probability per question, and nothing else. A
// question left out, or answered with another type or a number that is no
// probability, is left out of Answers; with none left, or a reply that is not
// the protocol, there is no answer at all.
func read(data []byte, questions map[string]Question) (Reply, error) {
	var got struct {
		Model   any                        `json:"model"`
		Answers map[string]json.RawMessage `json:"answers"`
		Usage   struct {
			InputTokens int      `json:"input_tokens"`
			Cost        *float64 `json:"cost"`
		} `json:"usage"`
	}
	if json.Unmarshal(data, &got) != nil {
		return Reply{}, Nonsense
	}
	spent := Reply{InputTokens: min(max(got.Usage.InputTokens, 0), MaxTokens)}
	if c := got.Usage.Cost; c != nil && *c >= 0 && *c <= MaxCostUSD {
		spent.CostUSD, spent.CostReported = *c, true
	}
	if name, _ := got.Model.(string); modelName.MatchString(name) {
		spent.Model = name
	}
	if got.Answers == nil {
		return spent, NoQuestions
	}
	answers := make(map[string]float64, len(questions))
	for id := range questions {
		var a struct {
			Type string   `json:"type"`
			Noul *float64 `json:"noul"`
		}
		if json.Unmarshal(got.Answers[id], &a) != nil || a.Type != "noul" || a.Noul == nil || *a.Noul < 0 || *a.Noul > 1 {
			continue
		}
		answers[id] = *a.Noul
	}
	if len(answers) == 0 && len(questions) > 0 {
		return spent, Nonsense
	}
	spent.Answers = answers
	return spent, nil
}
