package remote

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func marshalState(t *testing.T, s State) map[string]any {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStateSerialisesStepProgressURLAndLastContact(t *testing.T) {
	contact := time.Date(2026, 12, 13, 10, 4, 5, 0, time.FixedZone("x", -3*3600))
	m := marshalState(t, State{
		State: StateConnecting, Step: StepInstalling,
		Done: 512, Total: 2048,
		URL:         "https://login.tailscale.com/a/abc",
		LastContact: contact,
	})
	want := map[string]any{
		"state":       "connecting",
		"step":        "installing",
		"done":        float64(512),
		"total":       float64(2048),
		"progress":    0.25,
		"url":         "https://login.tailscale.com/a/abc",
		"lastContact": "2026-12-13T13:04:05Z", // UTC
	}
	for k, v := range want {
		if m[k] != v {
			t.Errorf("%s = %v, want %v (all: %v)", k, m[k], v, m)
		}
	}
	for _, k := range []string{"since", "error", "errorCode", "params", "next", "attempt"} {
		if _, ok := m[k]; ok {
			t.Errorf("%s present in a connecting state: %v", k, m)
		}
	}
}

func TestStateWithoutContactLeavesItOut(t *testing.T) {
	m := marshalState(t, State{State: StateConnecting, Step: StepDialing})
	if _, ok := m["lastContact"]; ok {
		t.Errorf("lastContact present though the server was never heard from: %v", m)
	}
	if m["step"] != "dialing" {
		t.Errorf("step = %v", m["step"])
	}
}

func TestOfflineStateCarriesTheCodedReason(t *testing.T) {
	since := time.Date(2026, 12, 13, 13, 0, 0, 0, time.UTC)
	m := marshalState(t, State{
		State: StateOffline, Since: since, LastContact: since.Add(-time.Minute),
		Err: workspace.NewCoded("remote.unsupported_platform", "unsupported", "os", "FreeBSD", "arch", "amd64"),
	})
	if m["state"] != "offline" || m["since"] != "2026-12-13T13:00:00Z" || m["lastContact"] != "2026-12-13T12:59:00Z" {
		t.Errorf("times: %v", m)
	}
	if m["errorCode"] != "remote.unsupported_platform" || m["error"] != "unsupported" {
		t.Errorf("error: %v", m)
	}
	params, _ := m["params"].(map[string]any)
	if params["os"] != "FreeBSD" || params["arch"] != "amd64" {
		t.Errorf("params = %v", m["params"])
	}
	if _, ok := m["step"]; ok {
		t.Errorf("step present offline: %v", m)
	}
}

func TestProgressIsCappedAndZeroWithoutTotal(t *testing.T) {
	if p := (State{Done: 10}).Progress(); p != 0 {
		t.Errorf("no total: %v", p)
	}
	if p := (State{Done: 20, Total: 10}).Progress(); p != 1 {
		t.Errorf("over total: %v", p)
	}
}
