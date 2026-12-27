package appupdate

import (
	"errors"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// When to download, and when not to try again (FR-12 of
// docs/prd/008-desktop-auto-update.md).

// Action is what to do about a release.
type Action string

const (
	ActionDownload Action = "download"
	// ActionWait is a download put off: a later check may start it.
	ActionWait Action = "wait"
	ActionNone Action = "none"
)

// ReasonInstall is a build given up on because installing it failed.
const ReasonInstall = "install"

// ReasonNoAnswer is a new version that was tried and never answered, given up
// after maxUnanswered days.
const ReasonNoAnswer = "no-answer"

const (
	maxNetworkFailures = 3
	// maxUnanswered ends the automatic tries of a build whose checks give no
	// answer, so it is not downloaded every day for ever.
	maxUnanswered      = 3
	maxInstallFailures = 2
	// retryEvery is from the check before a network failure to the one that
	// may try again: the next daily one.
	retryEvery = 24 * time.Hour
)

// Decision is a Policy's answer, and why when it is not to download.
type Decision struct {
	Action Action
	Reason string
	// Discard says to remove the update already kept.
	Discard bool
	// Needs is the macOS version wanted, with reason CheckSystem.
	Needs string
}

// Policy is the circumstances a manifest is judged in.
type Policy struct {
	Current string
	Now     func() time.Time
	// Ineligible is Eligibility's code, "" when the app can update itself.
	Ineligible string
	// NoRoom is RoomFor having refused.
	NoRoom bool
	// AutoOff is Download updates automatically turned off.
	AutoOff bool
	// Asked is a download the person pressed for.
	Asked bool
	// System is the macOS version (SystemVersion), "" when not known.
	System string
}

// Decide says what to do about m, with the history in st.
func (p *Policy) Decide(m update.Manifest, st State) Decision {
	none := func(why string) Decision { return Decision{Action: ActionNone, Reason: why} }
	switch p.Ineligible {
	case OffEnv, OffSetting, OffDev:
		return Decision{Action: ActionNone, Reason: p.Ineligible, Discard: true}
	}
	switch {
	case m.Archive == nil || !update.IsRelease(p.Current) || !update.Less(p.Current, m.Version):
		return none("")
	case p.Ineligible != "":
		return none(p.Ineligible)
	case st.Ready != nil && st.Ready.Version == m.Version && st.Ready.SHA256 == m.Archive.SHA256:
		return none("")
	}
	b := st.Builds[m.Archive.SHA256]
	switch {
	// Nobody can ask for what would not open.
	case b.NeedsSystem != "" && (p.System == "" || older(p.System, b.NeedsSystem)):
		return Decision{Action: ActionNone, Reason: CheckSystem, Needs: b.NeedsSystem}
	case b.Refused != "":
		return none(b.Refused)
	// The person asking starts both counts again (Manager.begin).
	case b.InstallFailures >= maxInstallFailures && !p.Asked:
		return none(ReasonInstall)
	case b.InstallUnanswered >= maxUnanswered && !p.Asked:
		if b.SelfCheckSilent {
			return none(ReasonNoAnswer)
		}
		return none(ReasonInstall)
	}
	if !p.Asked {
		now := p.Now()
		switch {
		case p.AutoOff:
			return none("")
		case b.Cancelled:
			return none(ReasonCancelled)
		case b.NetworkFailures >= maxNetworkFailures:
			return none(ReasonNetwork)
		case b.UnansweredTries >= maxUnanswered:
			return none(b.Unanswered)
		// A time further off than a day is a clock that was set back.
		case now.Before(b.RetryAfter) && b.RetryAfter.Sub(now) <= retryEvery:
			why := ReasonNetwork
			if b.Unanswered != "" {
				why = b.Unanswered
			}
			return Decision{Action: ActionWait, Reason: why}
		}
	}
	if p.NoRoom {
		return Decision{Action: ActionWait, Reason: ReasonDisk}
	}
	return Decision{Action: ActionDownload}
}

// Record notes in st what came of trying to download the archive with digest
// sha: err is what the stager returned. A full disk, another download and the
// app closing say nothing about the build. Anything else the disk refuses is
// tried again another day, a few times, like a check with no answer.
func Record(st *State, sha string, err error, now time.Time) {
	b := st.Builds[sha]
	// The next daily check after the one that led to this try.
	next := func() time.Time {
		since := st.CheckedAt
		if since.IsZero() || since.After(now) {
			since = now
		}
		return since.Add(retryEvery)
	}
	var check *VerifyError
	switch reason := Reason(err); {
	case err == nil:
		b.NetworkFailures, b.RetryAfter, b.Cancelled, b.Unanswered, b.UnansweredTries, b.NeedsSystem = 0, time.Time{}, false, "", 0, ""
	case reason == ReasonCancelled:
		b.Cancelled = true
	case reason == ReasonNetwork:
		b.NetworkFailures++
		b.RetryAfter, b.Unanswered = next(), ""
	case errors.As(err, &check) && check.Unanswered:
		b.RetryAfter, b.Unanswered = next(), check.Check
		b.UnansweredTries++
	case reason == ReasonDisk && !errors.Is(err, syscall.ENOSPC):
		b.RetryAfter, b.Unanswered = next(), ReasonDisk
		b.UnansweredTries++
	case reason == CheckSystem && errors.As(err, &check):
		b.NeedsSystem = check.Needs
	case reason == ReasonChecksum || reason == CheckTeam || reason == CheckSignature ||
		reason == CheckGatekeeper || reason == CheckVersion:
		b.Refused = reason
	default:
		return
	}
	if b == (Build{}) {
		delete(st.Builds, sha)
		return
	}
	if st.Builds == nil {
		st.Builds = map[string]Build{}
	}
	st.Builds[sha] = b
}
