package telemetry

import (
	"errors"
	"testing"
)

const testDSN = "https://public@collector.example/7"

// sendable is every condition met: an error report may leave.
func sendable() Conditions {
	return Conditions{Choice: Choice{NoticeVersion: NoticeVersion}, Destination: testDSN, Release: true}
}

func TestMaySend(t *testing.T) {
	no, yes := false, true
	cases := []struct {
		name   string
		change func(*Conditions)
		want   Reason
	}{
		{"all met", func(*Conditions) {}, ReasonNone},
		{"turned on", func(c *Conditions) { c.Choice.Enabled = &yes }, ReasonNone},
		{"own destination only", func(c *Conditions) { c.Destination = ""; c.Choice.Endpoint = testDSN }, ReasonNone},
		{"DO_NOT_TRACK", func(c *Conditions) { c.DoNotTrack = true }, ReasonDoNotTrack},
		{"unreadable choice", func(c *Conditions) { c.ChoiceErr = errors.New("x") }, ReasonUnreadableChoice},
		{"turned off", func(c *Conditions) { c.Choice.Enabled = &no }, ReasonOff},
		{"project off", func(c *Conditions) { c.ProjectOff = true }, ReasonProjectOff},
		{"silent daemon", func(c *Conditions) { c.ConnectedSilent = true }, ReasonConnectedSilent},
		{"project unreadable", func(c *Conditions) { c.ProjectErr = errors.New("x") }, ReasonUnreadableProject},
		{"dev build", func(c *Conditions) { c.Release = false }, ReasonDevBuild},
		{"test build", func(c *Conditions) { c.Testing = true }, ReasonDevBuild},
		{"CI", func(c *Conditions) { c.CI = true }, ReasonCI},
		{"no destination", func(c *Conditions) { c.Destination = "" }, ReasonNoDestination},
		{"own destination is no DSN", func(c *Conditions) { c.Choice.Endpoint = "https://collector.example/collect" }, ReasonBadEndpoint},
		{"notice never shown", func(c *Conditions) { c.Choice.NoticeVersion = 0 }, ReasonNoNotice},
		{"turned on, notice never shown", func(c *Conditions) { c.Choice = Choice{Enabled: &yes, Endpoint: testDSN} }, ReasonNoNotice},
	}
	for _, tc := range cases {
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

// Every combination of the yes/no conditions: a report leaves only when each
// one of them is met.
func TestMaySendEveryCombination(t *testing.T) {
	no := false
	breaks := []func(*Conditions){
		func(c *Conditions) { c.DoNotTrack = true },
		func(c *Conditions) { c.Choice.Enabled = &no },
		func(c *Conditions) { c.ProjectOff = true },
		func(c *Conditions) { c.Release = false },
		func(c *Conditions) { c.Testing = true },
		func(c *Conditions) { c.CI = true },
		func(c *Conditions) { c.Destination = "" },
		func(c *Conditions) { c.Choice.NoticeVersion = 0 },
	}
	for mask := range 1 << len(breaks) {
		c := sendable()
		for i, b := range breaks {
			if mask&(1<<i) != 0 {
				b(&c)
			}
		}
		if ok, why := MaySend(c); ok != (mask == 0) {
			t.Errorf("mask %08b: MaySend = %v, %q", mask, ok, why)
		}
	}
}

func TestValidDSN(t *testing.T) {
	for _, good := range []string{testDSN, "https://k@host.example:8443/sentry/12"} {
		if !ValidDSN(good) {
			t.Errorf("%q refused", good)
		}
	}
	for _, bad := range []string{
		"", "nonsense", "https://collector.example/collect", "https://collector.example/7",
		"http://k@collector.example/7", "https://k@collector.example", "https://k@collector.example/",
		"https://k@collector.example/abc", "https://k:secret@collector.example/7", "https://@collector.example/7",
		"https://k@/7", "https://k@collector.example/7?x=1", "https://k@collector.example/7#x",
		// Never a built-in or a personal address over plain http.
		"http://k@localhost/7", "http://k@127.0.0.1/7",
		// What the sender would refuse, or a shell or a linker flag would not
		// take whole.
		"https://k-y@collector.example/7", "https://k_y@collector.example/7", "https://k@collector.example/7/",
		"https://k@collector.example/99999999999999999999", "https://k@coll$(x).example/7",
		"https://k@collector.example/a b/7", "https://k@collector.example/$(x)/7",
		"https://k@collector.example/7\n", " https://k@collector.example/7", "https://k@collector.example/7 ",
		"\"https://k@collector.example/7\"",
	} {
		if ValidDSN(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

// Error reports and the usage ping are two choices: turning one on never turns
// on the other, and off silences both.
func TestUsageIsItsOwnChoice(t *testing.T) {
	no, yes := false, true
	for _, tc := range []struct {
		c    Choice
		want bool
	}{
		{Choice{}, false},
		{Choice{Enabled: &yes, Endpoint: testDSN}, false},
		{Choice{Usage: true}, true},
		{Choice{Enabled: &yes, Usage: true}, true},
		{Choice{Enabled: &no, Usage: true}, false},
	} {
		if got := tc.c.UsageOn(); got != tc.want {
			t.Errorf("%+v: UsageOn = %v, want %v", tc.c, got, tc.want)
		}
	}
}

// The sender and MaySend read a DSN with the same function: it gives the
// envelope URL, and plain http for this computer only.
func TestParseDSN(t *testing.T) {
	for dsn, want := range map[string]string{
		testDSN:                                 "https://collector.example/api/7/envelope/",
		"https://k@host.example:8443/sentry/12": "https://host.example:8443/sentry/api/12/envelope/",
		"http://k@127.0.0.1:9/1":                "http://127.0.0.1:9/api/1/envelope/",
		"http://k@[::1]:9/1":                    "http://[::1]:9/api/1/envelope/",
		"http://k@localhost/1":                  "http://localhost/api/1/envelope/",
		"http://k@collector.example/1":          "",
		"ftp://k@localhost/1":                   "",
	} {
		if got, _, _ := ParseDSN(dsn); got != want {
			t.Errorf("%q: %q, want %q", dsn, got, want)
		}
	}
}
