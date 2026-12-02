package chat

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
)

// nextUpdate is the next update event whose params contain kind.
func (r recorder) nextUpdate(t *testing.T, kind string) Event {
	t.Helper()
	for {
		e := r.next(t, KindUpdate)
		if strings.Contains(string(e.Update), `"sessionUpdate":"`+kind+`"`) {
			return e
		}
	}
}

func option(st State, category string) (acp.ConfigOption, bool) {
	for _, o := range st.Options {
		if o.Category == category {
			return o, true
		}
	}
	return acp.ConfigOption{}, false
}

func values(o acp.ConfigOption) string {
	var v []string
	for _, c := range o.Choices() {
		v = append(v, c.Value)
	}
	return strings.Join(v, ",")
}

// The session's state follows the agent, as claude-agent-acp drives it: an
// effort option that is absent at open and arrives in a
// config_option_update, set_config_option answers that bring the effort
// levels of the model just picked, a mode option with grouped choices that a
// current_mode_update moves too, the usage, and the model _meta names. Every
// update still reaches the window.
func TestStateFollowsTheAgent(t *testing.T) {
	s, rec := open(t, "CHAT_FAKE_RICH=1", "CHAT_FAKE_MODES=option")
	rec.nextUpdate(t, "config_option_update")
	st := s.State()
	eff, ok := option(st, "thought_level")
	if !ok || values(eff) != "low,high" || eff.CurrentValue != "low" {
		t.Fatalf("effort after config_option_update = %+v (%v)", eff, ok)
	}
	mode, ok := option(st, "mode")
	if !ok || len(mode.Choices()) != 3 || mode.Choices()[2].Group != "Danger" {
		t.Errorf("mode option = %+v", mode)
	}
	if st.Modes == nil || st.Modes.CurrentModeID != "default" || len(st.Modes.AvailableModes) != 3 {
		t.Errorf("modes = %+v", st.Modes)
	}
	if st.Model != "Model A (1M)" {
		t.Errorf("model from _meta = %q", st.Model)
	}
	if st.Usage != nil {
		t.Errorf("usage before any usage_update = %+v", st.Usage)
	}

	ctx := context.Background()
	if err := s.SetOption(ctx, "thought_level", "max"); err == nil {
		t.Error("model a offers no max effort, yet SetOption accepted it")
	}
	if err := s.SetOption(ctx, "model", "b"); err != nil {
		t.Fatal(err)
	}
	// The window hears the answer too: set_config_option's is no update.
	if e := rec.next(t, KindState); e.State == nil || len(e.State.Options) != 3 {
		t.Errorf("state event = %+v", e.State)
	} else if eff, _ := option(*e.State, "thought_level"); values(eff) != "low,high,max" {
		t.Errorf("state event's effort levels = %q", values(eff))
	}
	st = s.State()
	if m, _ := option(st, "model"); m.CurrentValue != "b" {
		t.Errorf("model after set = %v", m.CurrentValue)
	}
	if eff, _ = option(st, "thought_level"); values(eff) != "low,high,max" {
		t.Errorf("effort levels of model b = %q (the set_config_option answer was not applied)", values(eff))
	}
	if err := s.SetOption(ctx, "thought_level", "max"); err != nil {
		t.Errorf("max effort on model b: %v", err)
	}
	if eff, _ = option(s.State(), "thought_level"); eff.CurrentValue != "max" {
		t.Errorf("effort = %v", eff.CurrentValue)
	}

	// The mode goes through the mode option (the fake refuses set_mode).
	if err := s.SetMode(ctx, "plan"); err != nil {
		t.Fatal(err)
	}
	st = s.State()
	if mode, _ = option(st, "mode"); mode.CurrentValue != "plan" || st.Modes.CurrentModeID != "plan" {
		t.Errorf("after SetMode: option %v, modes %q", mode.CurrentValue, st.Modes.CurrentModeID)
	}
	if err := s.SetMode(ctx, "yolo"); err == nil || !strings.Contains(err.Error(), "default, plan, bypassPermissions") {
		t.Errorf("SetMode with an unoffered mode: %v", err)
	}

	// The agent switches mode itself (ExitPlanMode): current_mode_update.
	if err := s.Send("mode:default"); err != nil {
		t.Fatal(err)
	}
	rec.nextUpdate(t, "current_mode_update")
	st = s.State()
	if mode, _ = option(st, "mode"); mode.CurrentValue != "default" || st.Modes.CurrentModeID != "default" {
		t.Errorf("after current_mode_update: option %v, modes %q", mode.CurrentValue, st.Modes.CurrentModeID)
	}
	p := rec.next(t, KindPermission)
	_ = s.Answer(p.Permission.ID, "yes")
	rec.next(t, KindTurnEnd)

	if err := s.Send("usage"); err != nil {
		t.Fatal(err)
	}
	rec.nextUpdate(t, "usage_update")
	st = s.State()
	if st.Usage == nil || st.Usage.Used != 1200 || st.Usage.Size != 200000 || st.Usage.Cost == nil || st.Usage.Cost.Amount != 0.5 || st.Usage.Cost.Currency != "USD" {
		t.Errorf("usage = %+v", st.Usage)
	}
	if st.Model != "Model B" {
		t.Errorf("model after a usage_update naming it = %q", st.Model)
	}
	p = rec.next(t, KindPermission)
	_ = s.Answer(p.Permission.ID, "yes")
	rec.next(t, KindTurnEnd)

	// State is a copy: changing it changes nothing in the session.
	st.Options[0].CurrentValue = "zzz"
	st.Modes.CurrentModeID = "zzz"
	if again := s.State(); again.Options[0].CurrentValue == "zzz" || again.Modes.CurrentModeID == "zzz" {
		t.Error("State shares memory with the session")
	}
}

// An agent with modes but no mode option: SetMode uses session/set_mode
// (the fake refuses a mode set_config_option) and only offered modes.
func TestSetModeWithSessionModes(t *testing.T) {
	s, rec := open(t, "CHAT_FAKE_RICH=1", "CHAT_FAKE_MODES=modes")
	rec.nextUpdate(t, "config_option_update")
	if _, ok := option(s.State(), "mode"); ok {
		t.Fatal("the fake offered a mode option")
	}
	ctx := context.Background()
	if err := s.SetMode(ctx, "plan"); err != nil {
		t.Fatal(err)
	}
	if e := rec.next(t, KindState); e.State == nil || e.State.Modes == nil || e.State.Modes.CurrentModeID != "plan" {
		t.Errorf("state event = %+v", e.State)
	}
	if got := s.State().Modes.CurrentModeID; got != "plan" {
		t.Errorf("current mode = %q", got)
	}
	if err := s.SetMode(ctx, "yolo"); err == nil || !strings.Contains(err.Error(), "default, plan, bypassPermissions") {
		t.Errorf("SetMode with an unoffered mode: %v", err)
	}
}

// An agent with neither: SetMode says so, and State has no modes.
func TestSetModeWithoutModes(t *testing.T) {
	s, _ := open(t)
	if err := s.SetMode(context.Background(), "plan"); err == nil || !strings.Contains(err.Error(), "no modes") {
		t.Errorf("SetMode: %v", err)
	}
	if st := s.State(); st.Modes != nil || len(st.Options) != 1 {
		t.Errorf("state = %+v", st)
	}
}
