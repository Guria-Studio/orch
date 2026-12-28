package telemetry

import (
	"errors"
	"testing"
)

// What a computer tells a server: yes only for a person who was shown the
// notice and left it on.
func TestAnswer(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name   string
		change func(*Conditions)
		want   Answer
	}{
		{"shown and left on", func(*Conditions) {}, AnswerYes},
		{"no collector in the computer's own build", func(c *Conditions) { c.Release, c.Destination, c.CI = false, "", true }, AnswerYes},
		{"notice not shown", func(c *Conditions) { c.Choice.NoticeVersion = 0 }, AnswerUnknown},
		{"turned off", func(c *Conditions) { c.Choice.Enabled = &no }, AnswerNo},
		{"turned off, never shown", func(c *Conditions) { c.Choice = Choice{Enabled: &no} }, AnswerNo},
		{"DO_NOT_TRACK", func(c *Conditions) { c.DoNotTrack = true }, AnswerNo},
		{"unreadable choice", func(c *Conditions) { c.ChoiceErr = errors.New("x") }, AnswerNo},
	} {
		c := sendable()
		tc.change(&c)
		if got := c.Answer(); got != tc.want {
			t.Errorf("%s: Answer = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// On a server: a connected computer's no stops everything, its yes stands in
// for the notice not shown there, and neither lifts any other condition.
func TestMaySendWithConnectedComputers(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name   string
		change func(*Conditions)
		want   Reason
	}{
		{"one said yes, the server showed nothing", func(c *Conditions) { c.Choice.NoticeVersion = 0; c.ConnectedOn = true }, ReasonNone},
		{"one said no", func(c *Conditions) { c.ConnectedOff = true }, ReasonConnectedOff},
		{"yes and no", func(c *Conditions) { c.ConnectedOn, c.ConnectedOff = true, true }, ReasonConnectedOff},
		{"the server is off", func(c *Conditions) { c.Choice.Enabled = &no; c.ConnectedOn = true }, ReasonOff},
		{"the server has DO_NOT_TRACK", func(c *Conditions) { c.DoNotTrack, c.ConnectedOn = true, true }, ReasonDoNotTrack},
		{"the server's build", func(c *Conditions) { c.Release, c.ConnectedOn = false, true }, ReasonDevBuild},
		{"the server has no collector", func(c *Conditions) { c.Destination, c.ConnectedOn = "", true }, ReasonNoDestination},
		{"a project is off", func(c *Conditions) { c.ProjectOff, c.ConnectedOn = true, true }, ReasonProjectOff},
	} {
		c := sendable()
		tc.change(&c)
		ok, why := MaySend(c)
		if why != tc.want || ok != (tc.want == ReasonNone) {
			t.Errorf("%s: MaySend = %v, %q; want %q", tc.name, ok, why, tc.want)
		}
		if !ok && c.Text(why) == "" {
			t.Errorf("%s: no words for %q", tc.name, why)
		}
	}
}
