package doctor

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

// fakeServer answers every address with status, and resolves every name to ip.
func fakeServer(t *testing.T, status int, ip string) (OpenServers, *int) {
	t.Helper()
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked++
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	addr := srv.Listener.Addr().String()
	return OpenServers{
		Client: &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, network, addr)
			},
		}},
		Lookup: func(context.Context, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr(ip)}, nil
		},
	}, &asked
}

func serverRoute(server string) router.Router {
	return router.Router{"opencode/mine": {Backend: model.BackendOpencode, CLIModel: "mine/x", Server: &server}}
}

const publicIP = "203.0.113.7"

func TestOpenServerWarns(t *testing.T) {
	o, _ := fakeServer(t, http.StatusOK, publicIP)
	c, ok := o.Check(context.Background(), serverRoute("http://models.example.com:8000/tunnel-secret-path/v1"))
	if !ok || c.Status != StatusWarn {
		t.Fatalf("check = %+v, %v", c, ok)
	}
	for _, want := range []string{"http://models.example.com:8000", "opencode/mine"} {
		if !strings.Contains(c.Detail, want) {
			t.Errorf("detail %q does not say %q", c.Detail, want)
		}
	}
	if strings.Contains(c.Detail+c.Remediation, "secret") {
		t.Errorf("the server is not redacted: %q", c.Detail)
	}
}

// A public list does not say that completions are open too, and the text says
// no more than the check saw. A name that only ends like a hosted API's is not it.
func TestOpenServerSaysWhatItSaw(t *testing.T) {
	o, _ := fakeServer(t, http.StatusOK, publicIP)
	c, _ := o.Check(context.Background(), serverRoute("http://notopenrouter.ai/v1"))
	if c.Status != StatusWarn || !strings.Contains(c.Detail, "list their models to anyone without a key") ||
		!strings.Contains(c.Remediation, "asks for one to answer") || strings.Contains(c.Remediation, "can use it") {
		t.Errorf("check = %+v", c)
	}
}

// A pi route's server is the one models.json names.
func TestOpenServerFromPiModels(t *testing.T) {
	o, _ := fakeServer(t, http.StatusOK, publicIP)
	o.PiDir = t.TempDir()
	if err := os.WriteFile(filepath.Join(o.PiDir, "models.json"),
		[]byte(`{"providers":{"mine":{"baseUrl":"http://models.example.com/v1","api":"openai-completions"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c, ok := o.Check(context.Background(), router.Router{"pi/x": {Backend: model.BackendPi, CLIModel: "mine/x"}})
	if !ok || c.Status != StatusWarn {
		t.Errorf("check = %+v, %v", c, ok)
	}
}

func TestOpenServerHealthy(t *testing.T) {
	for name, c := range map[string]struct {
		server string
		status int
		ip     string
		asked  int
	}{
		"asks for a key":           {"http://models.example.com/v1", http.StatusUnauthorized, publicIP, 1},
		"forbids":                  {"http://models.example.com/v1", http.StatusForbidden, publicIP, 1},
		"no models list":           {"http://models.example.com/v1", http.StatusNotFound, publicIP, 1},
		"down":                     {"http://models.example.com/v1", http.StatusBadGateway, publicIP, 1},
		"loopback":                 {"http://127.0.0.1:8000/v1", http.StatusOK, publicIP, 0},
		"loopback ipv6":            {"http://[::1]:8000/v1", http.StatusOK, publicIP, 0},
		"localhost":                {"http://localhost:8000/v1", http.StatusOK, publicIP, 0},
		"private":                  {"http://192.168.1.20:8000/v1", http.StatusOK, publicIP, 0},
		"a tailnet":                {"http://100.101.102.103:8000/v1", http.StatusOK, publicIP, 0},
		"a name of the LAN":        {"http://gpu.example.com/v1", http.StatusOK, "10.0.0.5", 0},
		"its key in the query":     {"http://models.example.com/v1?key=abc", http.StatusOK, publicIP, 0},
		"a hosted API":             {"http://openrouter.ai/api/v1", http.StatusOK, publicIP, 0},
		"a hosted API's subdomain": {"http://eu.OpenRouter.ai./api/v1", http.StatusOK, publicIP, 0},
	} {
		t.Run(name, func(t *testing.T) {
			o, asked := fakeServer(t, c.status, c.ip)
			got, ok := o.Check(context.Background(), serverRoute(c.server))
			if !ok || got.Status != StatusOK {
				t.Errorf("check = %+v, %v", got, ok)
			}
			if *asked != c.asked {
				t.Errorf("asked %d times, want %d", *asked, c.asked)
			}
		})
	}
}

func TestOpenServerWithNoServer(t *testing.T) {
	o, _ := fakeServer(t, http.StatusOK, publicIP)
	if c, ok := o.Check(context.Background(), serverRoute(model.ServerNone)); ok {
		t.Errorf("check = %+v", c)
	}
}

// A captured-shaped `pi --list-models` table: 128K is what pi shows when
// models.json does not say.
const piTable = `provider  model        context  max-out  thinking  images
mine      unsaid       128K     16.4K    no        no
mine      said         32.8K    4.1K     no        no
`

func piRouter(cliModel string, small bool) router.Router {
	e := model.RouteEntry{Backend: model.BackendPi, CLIModel: cliModel}
	if small {
		size := model.TaskSizeSmall
		e.TaskSize = &size
	}
	return router.Router{"pi/x": e}
}

func TestPiContext(t *testing.T) {
	c, ok := CheckPiContext(piRouter("mine/unsaid", true), []byte(piTable))
	if !ok || c.Status != StatusWarn || !strings.Contains(c.Detail, "pi/x (mine/unsaid)") ||
		!strings.Contains(c.Remediation, "contextWindow") || !strings.Contains(c.Remediation, "models.json") {
		t.Errorf("unsaid: %+v, %v", c, ok)
	}
	if c, ok := CheckPiContext(piRouter("mine/said", true), []byte(piTable)); !ok || c.Status != StatusOK {
		t.Errorf("said: %+v, %v", c, ok)
	}
	if c, ok := CheckPiContext(piRouter("mine/unsaid", true), nil); !ok || c.Status != StatusSkip {
		t.Errorf("no list: %+v, %v", c, ok)
	}
	// Only a small route: a big model may well have 128K.
	if c, ok := CheckPiContext(piRouter("mine/unsaid", false), []byte(piTable)); ok {
		t.Errorf("not small: %+v", c)
	}
}
