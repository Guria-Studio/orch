package judge

// Under go test nothing of the person's is reached, whatever a test forgot to
// set: the personal files are only where TestDirEnv says, else there are none,
// and a request goes only to a server the test said is its own. In the binary
// people run neither has any effect.

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// TestDirEnv names the folder of the personal files under go test. It is read
// only there: no environment variable moves a person's files.
const TestDirEnv = "ORCH_TEST_JUDGE_DIR"

var errNoTestStore = errors.New("under go test there is no personal judge file: set " + TestDirEnv)

// Path is ~/.orch/judge.json.
func Path() (string, error) { return personal("judge.json", approvals.Dir) }

// approvalsPath is where the judge's approvals are: the same ~/.orch.
func approvalsPath() (string, error) { return personal("approvals.json", approvals.Dir) }

func personal(name string, dir func() (string, error)) (string, error) {
	if testing.Testing() {
		if d := os.Getenv(TestDirEnv); d != "" {
			return filepath.Join(d, name), nil
		}
		return "", errNoTestStore
	}
	d, err := dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(d, name), nil
}

var (
	testServersMu sync.Mutex
	testServers   = map[string]int{}
)

// AllowTestServer lets a test's own server be asked, until forget.
func AllowTestServer(address string) (forget func()) {
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		return func() {}
	}
	count := func(by int) {
		testServersMu.Lock()
		defer testServersMu.Unlock()
		testServers[u.Host] += by
	}
	count(1)
	return func() { count(-1) }
}

// guarded is the client's transport: under go test it refuses every other
// address before anything is dialled.
type guarded struct{ to http.RoundTripper }

func (g guarded) RoundTrip(r *http.Request) (*http.Response, error) {
	if testing.Testing() {
		testServersMu.Lock()
		own := testServers[r.URL.Host] > 0
		testServersMu.Unlock()
		if !own {
			if r.Body != nil {
				_ = r.Body.Close()
			}
			return nil, errors.New("under go test only the test's own server is asked")
		}
	}
	return g.to.RoundTrip(r)
}
