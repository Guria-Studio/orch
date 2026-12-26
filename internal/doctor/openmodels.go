package doctor

// What a model of one's own relies on (F31): a server others cannot use, and a
// context pi was told.

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/router"
)

// OpenServers is what the check of the routes' model servers reaches through.
type OpenServers struct {
	// PiDir holds the models.json a pi route takes its server from.
	PiDir string
	// Client asks the server; nil is http.DefaultClient.
	Client *http.Client
	// Lookup resolves a host's name; nil is the system's resolver.
	Lookup func(context.Context, string) ([]netip.Addr, error)
}

// hostedAPIs publish their model list to anyone and ask for a key to answer,
// so their list says nothing; their subdomains are theirs too.
var hostedAPIs = []string{"openrouter.ai"}

// Check warns of a server that lists its models with no key at an address that
// is not loopback or private. No check when no route has a server.
func (o OpenServers) Check(ctx context.Context, r router.Router) (Check, bool) {
	const name = "server.open"
	routes := map[string][]string{} // server -> its routes, sorted
	for _, k := range r.Keys() {
		if s := providers.ServerURL(r[k], o.PiDir); s != "" {
			routes[s] = append(routes[s], k)
		}
	}
	if len(routes) == 0 {
		return Check{}, false
	}
	var (
		mu   sync.Mutex
		wg   sync.WaitGroup
		open []string
	)
	for server, keys := range routes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if !o.public(ctx, server) || !providers.ServesWithoutKey(ctx, o.Client, server) {
				return
			}
			mu.Lock()
			defer mu.Unlock()
			open = append(open, fmt.Sprintf("%s (%s)", providers.RedactServer(server), strings.Join(keys, ", ")))
		}()
	}
	wg.Wait()
	if len(open) == 0 {
		return Check{Name: name, Status: StatusOK, Detail: "no model server lists its models without a key at a public address"}, true
	}
	slices.Sort(open)
	return Check{
		Name: name, Status: StatusWarn,
		Detail:      "model server(s) at a public address list their models to anyone without a key: " + strings.Join(open, "; "),
		Remediation: "Check that the server asks for one to answer, or reach it over a private network.",
	}, true
}

// cgnat is the shared address space a tailnet uses: not reachable from the
// internet.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// public is whether server is one to ask: at an address others can reach, and
// neither a hosted API's nor one with a query, taken for its key. A name that
// does not resolve is not said to be public.
func (o OpenServers) public(ctx context.Context, server string) bool {
	u, err := url.Parse(server)
	if err != nil || u.RawQuery != "" {
		return false
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if host == "" || host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return false
	}
	if slices.ContainsFunc(hostedAPIs, func(d string) bool { return host == d || strings.HasSuffix(host, "."+d) }) {
		return false
	}
	var addrs []netip.Addr
	if ip, err := netip.ParseAddr(host); err == nil {
		addrs = []netip.Addr{ip}
	} else {
		lookup := o.Lookup
		if lookup == nil {
			lookup = func(ctx context.Context, host string) ([]netip.Addr, error) {
				return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			}
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if addrs, err = lookup(ctx, host); err != nil {
			return false
		}
	}
	return slices.ContainsFunc(addrs, func(ip netip.Addr) bool {
		ip = ip.Unmap()
		return !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsUnspecified() && !cgnat.Contains(ip)
	})
}

// piUnsaidContext is what pi lists for a model whose context window
// models.json does not say: 128000.
const piUnsaidContext = "128K"

// CheckPiContext warns of a small pi route whose model list shows the context
// pi assumes: a small model seldom has it, and pi would send it more than it
// holds. list is `pi --list-models`'s output, nil when it could not be read.
// No check when no pi route is small.
func CheckPiContext(r router.Router, list []byte) (Check, bool) {
	const name = "models.context"
	var small []string
	for _, k := range r.Keys() {
		if r[k].Backend == model.BackendPi && r[k].SmallTasks() {
			small = append(small, k)
		}
	}
	if len(small) == 0 {
		return Check{}, false
	}
	contexts := providers.PiContexts(list)
	if len(contexts) == 0 {
		return Check{Name: name, Status: StatusSkip, Detail: "pi's model list could not be read: the small routes' context is not checked"}, true
	}
	var unsaid []string
	for _, k := range small {
		if contexts[r[k].CLIModel] == piUnsaidContext {
			unsaid = append(unsaid, fmt.Sprintf("%s (%s)", k, r[k].CLIModel))
		}
	}
	if len(unsaid) > 0 {
		return Check{
			Name: name, Status: StatusWarn,
			Detail: fmt.Sprintf("%d small pi route(s) show %s of context, what pi assumes when nothing says: %s",
				len(unsaid), piUnsaidContext, strings.Join(unsaid, "; ")),
			Remediation: "Declare `contextWindow` for the model in pi's `models.json`, with what its server really holds.",
		}, true
	}
	return Check{Name: name, Status: StatusOK, Detail: "no small pi route shows the context pi assumes"}, true
}
