package dashboard

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/router"
)

// The state of the open models (F31), the IDE's panel. An operator read, on no
// stakeholder allow-list.

func (s *Server) openModelRoutes() []route {
	return []route{{pattern: "GET /api/open-models", name: "api_open_models", handler: s.handleOpenModels}}
}

const (
	serverIsUp   = "up"
	serverIsDown = "down"
	// openHandovers bounds the list.
	openHandovers = 50
)

type openModelsPayload struct {
	Servers   []openServer   `json:"servers"`
	Handovers []openHandover `json:"handovers"`
}

type openServer struct {
	// Server is the address as providers.RedactServer shows it.
	Server string   `json:"server"`
	State  string   `json:"state"`
	Routes []string `json:"routes"`
	// Running and Pending are the tasks its routes have at work and at todo.
	Running int `json:"running"`
	Pending int `json:"pending"`
	// IdleS is the seconds since a task last ran on its routes, 0 while one
	// runs, null when none ever did.
	IdleS *int `json:"idle_s"`
}

type openHandover struct {
	Task  string `json:"task"`
	From  string `json:"from"`
	To    string `json:"to"`
	Cause string `json:"cause"`
	At    string `json:"at"`
}

func (s *Server) handleOpenModels(w http.ResponseWriter, r *http.Request) {
	out, err := s.openModels(r.Context())
	if err != nil {
		s.failRead(w, "open models", err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) openModels(ctx context.Context) (openModelsPayload, error) {
	out := openModelsPayload{Servers: []openServer{}, Handovers: []openHandover{}}
	if s.state == nil {
		return out, errNoBackend
	}
	v, err := s.loadTasks(ctx)
	if err != nil {
		return out, err
	}
	events, err := s.state.AllEvents(ctx, 0)
	if err != nil {
		return out, err
	}
	all := project.Handovers(events)
	for _, h := range slices.Backward(all[max(0, len(all)-openHandovers):]) {
		out.Handovers = append(out.Handovers, openHandover(h))
	}

	// A router that does not load names no server, as `orch run` has none.
	rtr, _ := router.Load(s.paths.RouterYAML())
	piDir := providers.PiAgentDir()
	var addresses []string
	keys := map[string][]string{}
	// of is the address of each route, ran that of each CLI and model.
	of, ran := map[string]string{}, map[string]string{}
	for _, key := range rtr.Keys() {
		e := rtr[key]
		address := providers.ServerKey(e, piDir)
		if address == "" {
			continue
		}
		if keys[address] == nil {
			addresses = append(addresses, address)
		}
		keys[address] = append(keys[address], key)
		of[key] = address
		ran[string(e.Backend)+"/"+e.CLIModel] = address
		if e.FallbackCLIModel != nil {
			ran[string(e.Backend)+"/"+*e.FallbackCLIModel] = address
		}
	}
	if len(addresses) == 0 {
		return out, nil
	}

	dispatches, err := s.state.InFlightDispatches(ctx)
	if err != nil {
		return out, err
	}
	spend, err := s.state.AllSpend(ctx, time.Time{})
	if err != nil {
		return out, err
	}
	atWork := map[string]bool{}
	for _, d := range dispatches {
		atWork[d.TaskID] = true
	}
	running, pending := map[string]int{}, map[string]int{}
	moved := handovers(v.Tasks, events)
	for _, t := range v.Tasks {
		key := t.Model
		if h := moved[t.ID]; h != nil {
			key = h.To
		}
		switch {
		case of[key] == "":
		case atWork[t.ID]:
			running[of[key]]++
		case t.Status == model.StatusTodo:
			pending[of[key]]++
		}
	}
	last := map[string]time.Time{}
	for _, row := range spend {
		address := ran[row.Backend+"/"+row.Model]
		if at, ok := project.ParseTS(row.TS); ok && address != "" && at.After(last[address]) {
			last[address] = at
		}
	}

	states := probeServers(ctx, addresses)
	for i, address := range addresses {
		row := openServer{
			Server: providers.RedactServer(address), State: states[i], Routes: keys[address],
			Running: running[address], Pending: pending[address],
		}
		if at, used := last[address]; row.Running > 0 {
			row.IdleS = new(int)
		} else if used {
			idle := max(0, int(s.now().Sub(at).Seconds()))
			row.IdleS = &idle
		}
		out.Servers = append(out.Servers, row)
	}
	return out, nil
}

// probeServers asks every server at once, so a page waits for the slowest
// probe and not for their sum.
func probeServers(ctx context.Context, addresses []string) []string {
	states := make([]string, len(addresses))
	var wg sync.WaitGroup
	for i, address := range addresses {
		wg.Go(func() {
			states[i] = serverIsUp
			if providers.Probe(ctx, nil, address) != nil {
				states[i] = serverIsDown
			}
		})
	}
	wg.Wait()
	return states
}
