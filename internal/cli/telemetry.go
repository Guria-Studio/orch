package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/update"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// telemetryStatus is `orch telemetry status --json`.
type telemetryStatus struct {
	// ErrorReports is whether the person leaves them on; MaySend whether one
	// may leave now, and Reason and Detail why not.
	ErrorReports bool             `json:"errorReports"`
	MaySend      bool             `json:"maySend"`
	Reason       telemetry.Reason `json:"reason"`
	Detail       string           `json:"detail"`
	Usage        bool             `json:"usage"`
	InstallID    string           `json:"installId"`
	// Problem is something wrong in the file, whatever else holds a report back.
	Problem string `json:"problem,omitempty"`
}

// telemetryConditions is choice.Current; tests give it a build with a collector.
var telemetryConditions = choice.Current

// conditionsHere is what decides whether an error report may leave from here.
func conditionsHere(flags *projectFlags, version string) (telemetry.Conditions, bool) {
	var off bool
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err == nil {
		off, err = config.TelemetryOff(paths)
	}
	return withConnected(telemetryConditions(update.IsRelease(version), off, err), askTimeout), err == nil && !off
}

// withConnected is c with what the computers connected to this server's daemon
// said, asked only when it could change the answer and for at most wait. A
// daemon that is there and does not answer in time is no permission: one of its
// computers may have said no.
func withConnected(c telemetry.Conditions, wait time.Duration) telemetry.Conditions {
	if may, why := telemetry.MaySend(c); !may && why != telemetry.ReasonNoNotice {
		return c
	}
	got, err := connectedComputers(wait)
	switch {
	case err == nil:
		c.ConnectedOn, c.ConnectedOff = got.On, got.Off
	case errors.Is(err, context.DeadlineExceeded):
		c.Choice.NoticeVersion, c.ConnectedOn = 0, false
	}
	return c
}

// askTimeout bounds the question to this user's daemon, after a command and
// after a failure (capture asks more briefly as one starts).
const askTimeout = 500 * time.Millisecond

// connectedComputers asks this user's workspace daemon what the computers
// connected to it said. The error is context.DeadlineExceeded when one did not
// answer in wait. Tests replace it.
var connectedComputers = func(wait time.Duration) (wire.Connected, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return wire.Connected{}, err
	}
	exe, _ := os.Executable() // "": not an install, the build is unknown
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	got, err := daemon.Ask(ctx, home, sshx.InstalledKey(home, exe))
	if err != nil && (ctx.Err() != nil || errors.Is(err, os.ErrDeadlineExceeded)) {
		err = context.DeadlineExceeded
	}
	return got, err
}

func currentTelemetry(flags *projectFlags, version string) telemetryStatus {
	c, projectAllows := conditionsHere(flags, version)
	ok, why := telemetry.MaySend(c)
	st := telemetryStatus{
		ErrorReports: c.ChoiceErr == nil && !c.Choice.Off() && !c.DoNotTrack,
		MaySend:      ok, Reason: why, Detail: c.Text(why),
		Usage:     !c.DoNotTrack && projectAllows && c.Choice.UsageOn() && c.Choice.UsageEndpoint != "",
		InstallID: choice.InstallID(),
	}
	if e := c.Choice.Endpoint; e != "" && !telemetry.ValidDSN(e) {
		st.Problem = telemetry.BadEndpointText
	}
	return st
}

func printTelemetryStatus(w io.Writer, st telemetryStatus) error {
	onOff := map[bool]string{true: "on", false: "off"}
	sending := "yes"
	if !st.MaySend {
		sending = "no: " + st.Detail
	}
	number := st.InstallID
	if number == "" {
		number = "none yet"
	}
	_, err := fmt.Fprintf(w, "Error reports:  %s\nSent from here: %s\nUsage ping:     %s\nInstall number: %s\n",
		onOff[st.ErrorReports], sending, onOff[st.Usage], number)
	if err == nil && st.Problem != "" && st.Reason != telemetry.ReasonBadEndpoint {
		_, err = fmt.Fprintf(w, "Problem:        %s\n", st.Problem)
	}
	return err
}

func newTelemetryCmd(flags *projectFlags, version string) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "telemetry",
		Short: "Your choice about anonymous telemetry on this computer",
		Long: "See and change, for yourself on this computer, what anonymous telemetry may\n" +
			"leave it. on, off and reset ask for a person at a terminal. The choice is\n" +
			"in ~/.orch/telemetry.json; a project can only turn telemetry off.",
		// Only so that a mistyped subcommand is an error and not the help.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	sub := func(use, short string, run func(*cobra.Command) error) *cobra.Command {
		one := &cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error { return run(c) },
		}
		cmd.AddCommand(one)
		return one
	}
	// change is a subcommand only a person runs, as `orch approve` is.
	change := func(use, short string, run func(io.Writer) error) {
		sub(use, short, func(c *cobra.Command) error {
			if startedByOrch() {
				return errors.New("orch telemetry " + use + " is for a person, and this is running inside something orch started (ORCH_TASK_ID, ORCH_HOOK_EVENT or ORCH_IN_RUN is set)")
			}
			if !approveAtTerminal(c.InOrStdin(), c.OutOrStdout()) {
				return errors.New("orch telemetry " + use + " is for a person: run it in a terminal")
			}
			return run(c.OutOrStdout())
		})
	}

	var asJSON bool
	status := sub("status", "What may be sent from here, and if not, why", func(c *cobra.Command) error {
		st := currentTelemetry(flags, version)
		if asJSON {
			return printCompactJSON(c.OutOrStdout(), st)
		}
		return printTelemetryStatus(c.OutOrStdout(), st)
	})
	status.Flags().BoolVar(&asJSON, "json", false, "machine readable")
	sub("show", "Print the last error report sent from this computer", func(c *cobra.Command) error {
		body, err := choice.LastSent()
		if err != nil {
			return err
		}
		if body == nil {
			_, err = fmt.Fprintln(c.OutOrStdout(), "No error report has been sent from this computer.")
			return err
		}
		_, err = c.OutOrStdout().Write(body)
		return err
	})
	change("on", "Turn error reports on", func(w io.Writer) error {
		if err := choice.TurnOn(); err != nil {
			return err
		}
		if _, err := showReportNotice(w, flags, version); err != nil {
			return err
		}
		return printTelemetryStatus(w, currentTelemetry(flags, version))
	})
	change("off", "Turn telemetry off and delete what was waiting to be sent", func(w io.Writer) error {
		if err := choice.TurnOff(); err != nil {
			return err
		}
		_, err := fmt.Fprintln(w, "Telemetry is off on this computer. Pending reports, crash files and the install number are deleted.")
		return err
	})
	change("reset", "Change the install number and drop the pending reports", func(w io.Writer) error {
		id, err := choice.Reset()
		if err != nil {
			return err
		}
		if id == "" {
			_, err = fmt.Fprintln(w, "The install number is deleted. Telemetry is off, so no new one is made.")
			return err
		}
		_, err = fmt.Fprintln(w, "New install number: "+id)
		return err
	})
	return cmd
}
