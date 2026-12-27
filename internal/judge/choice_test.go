package judge

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestDestinationsTable(t *testing.T) {
	var ids []string
	for _, d := range Destinations() {
		ids = append(ids, d.ID)
		if len(d.Models) == 0 || d.Models[0].ID != DefaultModel(d.ID) {
			t.Errorf("%s: %+v", d.ID, d.Models)
		}
		if got, ok := Info(d.ID); !ok || !reflect.DeepEqual(got, d) {
			t.Errorf("Info(%s) = %+v", d.ID, got)
		}
		fixed := d.ID == OpenRouter || d.ID == TypeSafe
		if d.KeyRequired != fixed || d.Editable == fixed || fixed != strings.HasPrefix(d.Address, "https://") {
			t.Errorf("%+v", d)
		}
	}
	if strings.Join(ids, " ") != "openrouter typesafe own 9router" {
		t.Errorf("ids %v", ids)
	}
	b, err := json.Marshal(Destinations()[0])
	if err != nil || !strings.Contains(string(b), `"keyRequired":true`) || !strings.Contains(string(b), `{"id":"typesafe/jev-1.16","price":"jev"}`) {
		t.Errorf("%s %v", b, err)
	}
}

func TestRoom(t *testing.T) {
	for _, tc := range []struct {
		destination, model string
		configured, want   int
	}{
		// Above about 32,000 bytes OpenRouter runs Jev in long-context mode.
		{OpenRouter, "typesafe/jev-1.16", 0, 11_000},
		{TypeSafe, "jev-1.16.0", 0, 30_000},
		{OpenRouter, "perplexity/pplx-decider-v1.3:free", 0, 200_000},
		{NineRouter, "oc/jev-1.13-free", 0, 11_000},
		{Own, "jev-1.16", 0, 11_000},
		{Own, "kev-latest", 0, 7_000},
		{TypeSafe, "something-else", 0, 7_000},
		{Own, "kev-latest", 90_000, 90_000},
		// Without its long-context header TypeSafe takes 32k per question.
		{TypeSafe, "jev-1.16.0", 90_000, 32_000},
	} {
		if got := Room(tc.destination, tc.model, tc.configured); got != tc.want {
			t.Errorf("Room(%s, %s, %d) = %d, want %d", tc.destination, tc.model, tc.configured, got, tc.want)
		}
	}
}

func TestChoiceIsThePersons(t *testing.T) {
	store, _ := home(t)
	load := func() Person {
		p, err := Load(store)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	// A project's suggestion is preselected and turns nothing on.
	if got := load().Selected("/a", OpenRouter, "vendor/m"); got != (Choice{Destination: OpenRouter, Model: "vendor/m"}) {
		t.Errorf("suggested: %+v", got)
	}
	if got := load().Selected("/a", NineRouter, ""); got.Model != "openrouter/typesafe/jev-1.13" || got.On {
		t.Errorf("suggested with no model: %+v", got)
	}
	if got := load().Selected("/a", "", "vendor/m"); got != (Choice{}) {
		t.Errorf("no suggestion: %+v", got)
	}
	if err := SetKey(store, Own, fakeKey); err != nil {
		t.Fatal(err)
	}
	want := Choice{On: true, Destination: Own, Model: "clef"}
	if err := SetChoice(store, "/a", want); err != nil {
		t.Fatal(err)
	}
	if got, ok := load().Choice("/a"); !ok || got != want {
		t.Errorf("chosen: %+v %v", got, ok)
	}
	if got := load().Selected("/a", OpenRouter, "vendor/m"); got != want {
		t.Errorf("the choice wins over the suggestion: %+v", got)
	}
	if _, ok := load().Choice("/b"); ok {
		t.Error("another folder has the choice")
	}
	want.On = false
	if err := SetChoice(store, "/a", want); err != nil {
		t.Fatal(err)
	}
	if got, ok := load().Choice("/a"); !ok || got != want || load().Access(Own).Key != fakeKey {
		t.Errorf("off keeps the choice and the key: %+v", got)
	}
	for name, bad := range map[string]Choice{
		"destination": {Destination: "openai", Model: "m"},
		"no model":    {On: true, Destination: Own},
		"model":       {Destination: Own, Model: "a b"},
	} {
		if err := SetChoice(store, "/a", bad); err == nil {
			t.Errorf("a bad %s was kept", name)
		}
	}
}

func TestToAsksForTheDataTerms(t *testing.T) {
	a := Access{URL: "https://openrouter.ai/api/v1/decisions", Key: fakeKey}
	got := To(OpenRouter, "typesafe/jev-1.16", a)
	if got.URL != a.URL || got.Key != fakeKey || got.Model != "typesafe/jev-1.16" ||
		!reflect.DeepEqual(got.Provider, map[string]any{"data_collection": "deny", "zdr": true}) {
		t.Errorf("%v %v %v", got.URL, got.Model, got.Provider)
	}
	if got := To(OpenRouter, "perplexity/x", a).Provider; !reflect.DeepEqual(got, map[string]any{"data_collection": "deny"}) {
		t.Errorf("%v", got)
	}
	if got := To(NineRouter, "m", Access{URL: "http://localhost:20128"}); got.URL != "http://localhost:20128/v1/systemone" || got.Provider != nil {
		t.Errorf("%v %v", got.URL, got.Provider)
	}
}

func TestTheBuiltInExample(t *testing.T) {
	s := serve(t, 200, `{"model":"m","answers":{"met":{"type":"noul","noul":0.97},"tests":{"type":"noul","noul":0.03}}}`)
	got := Test(context.Background(), Own, "m", Access{URL: s.URL})
	if got.Failure != "" || len(got.Answers) != 2 || got.Answers[0].Answer != Yes || got.Answers[0].P != 0.97 || got.Answers[1].P != 0.03 || got.Answers[1].Answer != No || got.Answers[0].Text == "" {
		t.Errorf("%+v", got)
	}
	for name, tc := range map[string]struct {
		destination string
		a           Access
		want        Failure
	}{
		"no key":     {OpenRouter, Access{URL: s.URL}, NoKey},
		"no address": {Own, Access{}, NoEndpoint},
		"refused":    {Own, Access{URL: serve(t, 401, "no "+fakeKey).URL, Key: fakeKey}, RefusedKey},
	} {
		got := Test(context.Background(), tc.destination, "m", tc.a)
		b, err := json.Marshal(got)
		if err != nil || got.Failure != tc.want || !strings.Contains(string(b), `"answers":[]`) {
			t.Errorf("%s: %s %v", name, b, err)
		}
		if strings.Contains(string(b), fakeKey) {
			t.Errorf("%s: the result holds the key", name)
		}
	}
}

// A request at Jev's default stays under OpenRouter's long-context mode: the
// room is in bytes three per token, less a tenth.
func TestJevsDefaultStaysOutOfLongContext(t *testing.T) {
	if bytes := Room(OpenRouter, "typesafe/jev-1.16", 0) * 3 * 9 / 10; bytes > 32_000 {
		t.Errorf("%d bytes", bytes)
	}
}
