package telemetry

import (
	"net/url"
	"strconv"
	"strings"
)

// The person's files, all in ~/.orch.
const (
	// ChoiceFile is their choice on this computer (Choice).
	ChoiceFile = "telemetry.json"
	// DataDir holds everything about error reports: turning them off removes
	// it whole.
	DataDir = "telemetry"
	// QueueDir, in DataDir, holds one pending report per file.
	QueueDir = "queue"
	// LastSentFile, in DataDir, is the exact body of the last report sent.
	LastSentFile = "last.envelope"
	// CrashDir, in DataDir, holds raw crash files before they become reports.
	CrashDir = "crash"
)

// NoticeVersion is the notice a person must have been shown before an error
// report leaves their computer. It goes up when what is sent changes.
const NoticeVersion = 1

// Choice is what ChoiceFile holds. Error reports and the usage ping are two
// choices with a collector each: nothing set for one turns on the other.
type Choice struct {
	// Enabled false turns everything off. Absent, error reports are on.
	Enabled       *bool  `json:"enabled"`
	NoticeVersion int    `json:"noticeVersion"`
	NoticeShownAt string `json:"noticeShownAt"`
	// Endpoint is the person's own collector of error reports, a DSN.
	Endpoint string `json:"endpoint"`
	// Usage turns on the usage ping, sent to UsageEndpoint. Both are written
	// by hand: no command sets them.
	Usage         bool   `json:"usage"`
	UsageEndpoint string `json:"usageEndpoint"`
}

// Off reports whether the person turned telemetry off.
func (c Choice) Off() bool { return c.Enabled != nil && !*c.Enabled }

// UsageOn reports whether the person asked for the usage ping.
func (c Choice) UsageOn() bool { return c.Usage && !c.Off() }

// ValidDSN reports whether s is where error reports can be sent:
// https://<key>@<host>/<project number>, with nothing else in it.
func ValidDSN(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.RawQuery != "" || u.Fragment != "" ||
		u.User == nil || u.User.Username() == "" {
		return false
	}
	if _, secret := u.User.Password(); secret {
		return false
	}
	_, err = strconv.ParseUint(u.Path[strings.LastIndex(u.Path, "/")+1:], 10, 64)
	return err == nil
}

// Conditions is everything that decides whether an error report may leave.
type Conditions struct {
	Choice    Choice
	ChoiceErr error
	// Destination is the collector built into this binary, empty in any build
	// that is not a published release.
	Destination string
	// Release is a binary built from a release tag; Testing one built by go test.
	Release, Testing bool
	CI, DoNotTrack   bool
	// ProjectOff is a project here with telemetry.enabled: false; ProjectErr
	// one whose config cannot be read, and so may say that.
	ProjectOff bool
	ProjectErr error
	// ConnectedOn and ConnectedOff are what the computers connected to this
	// server's orch said: one was shown the notice and left it on, one said no.
	ConnectedOn, ConnectedOff bool
	// ConnectedSilent is that daemon not answering in time: one of its
	// computers may have said no.
	ConnectedSilent bool
}

// Endpoint is where a report would go: the person's own collector when they
// name one, else the one built in.
func (c Conditions) Endpoint() string {
	if c.Choice.Endpoint != "" {
		return c.Choice.Endpoint
	}
	return c.Destination
}

// Reason says why no error report may leave. The values are stable.
type Reason string

// The reasons, in the order MaySend gives them.
const (
	ReasonNone              Reason = ""
	ReasonDoNotTrack        Reason = "do-not-track"
	ReasonUnreadableChoice  Reason = "unreadable-choice"
	ReasonOff               Reason = "off"
	ReasonConnectedOff      Reason = "connected-off"
	ReasonConnectedSilent   Reason = "connected-silent"
	ReasonProjectOff        Reason = "project-off"
	ReasonUnreadableProject Reason = "unreadable-project"
	ReasonDevBuild          Reason = "dev-build"
	ReasonCI                Reason = "ci"
	ReasonNoDestination     Reason = "no-destination"
	ReasonBadEndpoint       Reason = "bad-endpoint"
	ReasonNoNotice          Reason = "no-notice"
)

// MaySend reports whether an error report may leave now, and if not, why. It
// is the one place that decides.
func MaySend(c Conditions) (bool, Reason) {
	why := ReasonNone
	switch {
	case c.DoNotTrack:
		why = ReasonDoNotTrack
	case c.ChoiceErr != nil:
		why = ReasonUnreadableChoice
	case c.Choice.Off():
		why = ReasonOff
	case c.ConnectedOff:
		why = ReasonConnectedOff
	case c.ConnectedSilent:
		why = ReasonConnectedSilent
	case c.ProjectOff:
		why = ReasonProjectOff
	case c.ProjectErr != nil:
		why = ReasonUnreadableProject
	case !c.Release || c.Testing:
		why = ReasonDevBuild
	case c.CI:
		why = ReasonCI
	case c.Endpoint() == "":
		why = ReasonNoDestination
	case !ValidDSN(c.Endpoint()):
		why = ReasonBadEndpoint
	case c.Choice.NoticeVersion < NoticeVersion && !c.ConnectedOn:
		why = ReasonNoNotice
	}
	return why == ReasonNone, why
}

// BadEndpointText is what is wrong with a personal endpoint that is no DSN. It
// does not repeat it.
const BadEndpointText = "the endpoint in ~/.orch/telemetry.json is not a DSN (https://key@host/project-number)"

// Text is why, in words.
func (c Conditions) Text(why Reason) string {
	switch why {
	case ReasonDoNotTrack:
		return "DO_NOT_TRACK is set"
	case ReasonUnreadableChoice:
		return "your telemetry choice cannot be read: " + c.ChoiceErr.Error()
	case ReasonOff:
		return "you turned telemetry off"
	case ReasonConnectedOff:
		return "a computer connected to this server's orch turned telemetry off"
	case ReasonConnectedSilent:
		return "this server's orch daemon did not answer in time, and a connected computer may have said no"
	case ReasonProjectOff:
		return "this project's config.yaml turns telemetry off"
	case ReasonUnreadableProject:
		return "a project's config.yaml here cannot be read, and it may turn telemetry off"
	case ReasonDevBuild:
		return "this is a development or test build"
	case ReasonCI:
		return "CI is set"
	case ReasonNoDestination:
		return "no collector is built into this version, and your file names none"
	case ReasonBadEndpoint:
		return BadEndpointText
	case ReasonNoNotice:
		return "orch has not shown you its notice about error reports on this computer"
	}
	return ""
}
