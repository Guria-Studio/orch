package judge

import (
	"context"
	"errors"
	"net"
	"net/http"
	"slices"
	"testing"
)

// "localhost" is dialled at loopback, whatever the name resolves to.
func TestLocalhostDialsLoopbackOnly(t *testing.T) {
	var asked []string
	was := dial
	t.Cleanup(func() { dial = was })
	dial = func(_ context.Context, _, address string) (net.Conn, error) {
		asked = append(asked, address)
		return nil, errors.New("not dialled")
	}
	transport := client.Transport.(guarded).to.(*http.Transport)
	for address, want := range map[string][]string{
		"localhost:80":     {"127.0.0.1:80", "[::1]:80"},
		"LocalHost:80":     {"127.0.0.1:80", "[::1]:80"},
		"example.test:443": {"example.test:443"},
		"10.0.0.4:80":      {"10.0.0.4:80"},
	} {
		asked = nil
		if _, err := transport.DialContext(context.Background(), "tcp", address); err == nil {
			t.Fatalf("%s: no error", address)
		}
		if !slices.Equal(asked, want) {
			t.Errorf("%s dialled %q, want %q", address, asked, want)
		}
	}
}

// An address saved before and no longer allowed is said when it is used.
func TestAskRefusesASavedAddressThatIsNotAllowed(t *testing.T) {
	_, err := Ask(context.Background(), To(Own, "m", Access{URL: "http://box.localhost:8000", Key: "k"}), State{}, map[string]Question{"q": {}})
	if !errors.Is(err, BadAddress) {
		t.Errorf("err = %v, want %v", err, BadAddress)
	}
}
