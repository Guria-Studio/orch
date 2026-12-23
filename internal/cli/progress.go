package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strconv"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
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
				// What the project now says, not what was written: a
				// dashboard.yaml from before H-2 wins over config.yaml.
				_, cfg, err := loadProjectConfig(flags)
				if err != nil {
					return err
				}
				if cfg.Notifications.Progress.Enabled != on {
					return fmt.Errorf("%s is still %t: %s sets it and wins over config.yaml; change it there",
						progressKey, !on, filepath.Join(paths.Root, "dashboard.yaml"))
				}
				line := "progress reports off: a running `orch run` stops sending them at its next tick."
				if on {
					line = progressLine(cfg) + " A running `orch run` starts within one interval"
					if progressChannels(cfg) != "" {
						line += "; a webhook set after it started needs a restart"
					}
					line += "."
				}
				_, err = fmt.Fprintln(out, line)
				return err
			}
			return nil
		},
	}
}

// noteProgress is what `orch run` says about the progress report before it
// starts (#625), one line at most. It never asks: a question nobody is there
// to answer would hold an unattended run for good. So a webhook with no
// answer in config.yaml gets the two commands that give one, and a report
// that is on with no webhook gets where it goes. Otherwise nothing.
func noteProgress(w io.Writer, cfg config.Config) {
	p, channel := cfg.Notifications.Progress, progressChannels(cfg)
	switch {
	case channel != "" && !p.Asked:
		_, _ = fmt.Fprintf(w, "note: `orch notify progress on` sends a progress report to %s every %d min while a run works; "+
			"`orch notify progress off` hides this line.\n", channel, p.EveryMin)
	case channel == "" && p.Enabled:
		_, _ = fmt.Fprintln(w, "note: "+progressLine(cfg))
	}
}
