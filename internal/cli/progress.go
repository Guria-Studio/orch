package cli

import (
	"fmt"
	"io"
	"os"
	"strconv"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// progressKey is the switch `orch notify progress` and the consent questions
// write (#625).
const progressKey = "notifications.progress.enabled"

// progressReportQuestion is init's and start's consent question. A new
// project has no webhook yet, so it names where the report goes once it has.
func progressReportQuestion(everyMin int) string {
	return fmt.Sprintf("Send a progress report every %d minutes while `orch run` works? "+
		"It prints in the run's output, and goes to Slack/Discord once you set a webhook.", everyMin)
}

// progressChannels names the webhooks cfg configures: "Slack", "Discord",
// "Slack and Discord", or "" for none.
func progressChannels(cfg config.Config) string {
	n := cfg.Notifications
	switch {
	case n.SlackWebhook != "" && n.DiscordWebhook != "":
		return "Slack and Discord"
	case n.SlackWebhook != "":
		return "Slack"
	case n.DiscordWebhook != "":
		return "Discord"
	}
	return ""
}

// progressLine says where the report goes with it on: the channel and the
// run's output, or the output only and why.
func progressLine(cfg config.Config) string {
	p := cfg.Notifications.Progress
	every := fmt.Sprintf("every %d min", p.EveryMin)
	if p.OnlyOnChange {
		every += ", only when something changed,"
	}
	if ch := progressChannels(cfg); ch != "" {
		return fmt.Sprintf("progress reports on: %s to %s and the output of `orch run`.", every, ch)
	}
	return fmt.Sprintf("progress reports on: %s to the output of `orch run` only — no webhook is configured, "+
		"so nothing goes to a channel (set notifications.slack_webhook or notifications.discord_webhook).", every)
}

// newNotifyProgressCmd is `orch notify progress on|off|status` (#625).
func newNotifyProgressCmd(flags *projectFlags) *cobra.Command {
	return &cobra.Command{
		Use:   "progress on|off|status",
		Short: "Turn the periodic progress report of `orch run` on or off, or show it",
		Long: "Turn the periodic progress report of `orch run` on or off, or show how it is set.\n\n" +
			"The report — done/total, running and blocked tasks, spend, ETA and budget — goes to the " +
			"notifications webhooks and to the run's output every notifications.progress.every_min " +
			"minutes. on and off write notifications.progress.enabled in config.yaml, and a running " +
			"`orch run` follows the change at its next tick, without a restart.",
		Args:      cobra.MatchAll(cobra.ExactArgs(1), cobra.OnlyValidArgs),
		ValidArgs: []string{"on", "off", "status"},
		RunE: func(cmd *cobra.Command, args []string) error {
			paths, cfg, err := loadProjectConfig(flags)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			p := cfg.Notifications.Progress
			switch args[0] {
			case "status":
				state := "off"
				switch {
				case p.Enabled:
					state = fmt.Sprintf("on, every %d min", p.EveryMin)
					if p.OnlyOnChange {
						state += " (only when something changed)"
					}
				case !p.Asked:
					state = "off (never asked)"
				}
				to := progressChannels(cfg)
				if to == "" {
					to = "no webhook: the output of `orch run` only"
				}
				_, err := fmt.Fprintf(out, "progress reports: %s\nchannels: %s\n", state, to)
				return err
			case "on", "off":
				on := args[0] == "on"
				if err := config.Set(paths.ConfigYAML, paths.Root, map[string]string{progressKey: strconv.FormatBool(on)}); err != nil {
					return err
				}
				line := "progress reports off: a running `orch run` stops sending them at its next tick."
				if on {
					line = progressLine(cfg) + " A running `orch run` starts within one interval."
				}
				_, err := fmt.Fprintln(out, line)
				return err
			}
			return nil
		},
	}
}

// offerProgressReport asks the first interactive `orch run` whether to send
// the periodic progress report (#625): only when config.yaml never answered,
// a webhook is set (without one there is no channel to ask about), and a
// person is at the terminal — a non-TTY run never asks, and does what the
// config says: off when nobody answered, on when it is turned on there. The
// answer, yes or no, is written so it is asked once, and applied to cfg for
// this run. A write that fails is said, and the run goes on with the report
// off: consent that was not recorded is not consent this run acts on.
func offerProgressReport(in io.Reader, out io.Writer, interactive bool, paths config.Paths, cfg *config.Config) {
	p := cfg.Notifications.Progress
	channel := progressChannels(*cfg)
	if p.Asked || channel == "" || !interactive {
		return
	}
	yes, err := scaffold.NewWizardIO(in, out).ConfirmOrNo(
		fmt.Sprintf("Send a progress report every %d minutes to %s?", p.EveryMin, channel))
	if err != nil {
		_, _ = fmt.Fprintf(out, "progress reports stay off: %v\n", err)
		return
	}
	if err := config.Set(paths.ConfigYAML, paths.Root, map[string]string{progressKey: strconv.FormatBool(yes)}); err != nil {
		_, _ = fmt.Fprintf(out, "progress reports stay off: could not save the answer: %v\n", err)
		return
	}
	cfg.Notifications.Progress.Enabled, cfg.Notifications.Progress.Asked = yes, true
	if yes {
		_, _ = fmt.Fprintln(out, progressLine(*cfg)+" `orch notify progress off` stops them, even mid-run.")
		return
	}
	_, _ = fmt.Fprintln(out, "progress reports stay off; `orch notify progress on` turns them on.")
}

// canAsk reports whether a person is there to answer a question of `orch
// run`: a terminal on stdin, and one on out to show it. Not isTerminal, which
// takes any character device: /dev/null is one, and it is the stdin of a run
// the desktop or a cron starts, where running out of input would be written
// down as a "no".
func canAsk(in io.Reader, out io.Writer) bool {
	f, ok := in.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) && isTerminalWriter(out) // #nosec G115 -- a file descriptor fits in an int
}

// noteProgressWithoutWebhook says, before a run starts, that the progress
// report is on with no channel to send it to: it only prints in the run's
// output (#625). Nothing for a project that never turned it on.
func noteProgressWithoutWebhook(w io.Writer, cfg config.Config) {
	if cfg.Notifications.Progress.Enabled && progressChannels(cfg) == "" {
		_, _ = fmt.Fprintln(w, "note: "+progressLine(cfg))
	}
}
