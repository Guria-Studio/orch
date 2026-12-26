package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/project"
)

// newMetricsCmd is `orch metrics` (#538): how good the agents' work is, from
// every recorded attempt. The dashboard's /api/agent-metrics serves the same.
func newMetricsCmd(flags *projectFlags) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "metrics [--json]",
		Short: "First-attempt rate, retries and cost per done task, verify send-backs, review findings and CI after verify, by route and tier",
		Long: "Reads the attempts table, one row per finished attempt (recorded since orch v0.31). " +
			"Task figures count a task under the route and tier of its first attempt; " +
			"attempt figures count each attempt where it ran. " +
			"A second table lists each reviewer: the attempts it reviewed, the share it sent back, " +
			"what became of its findings and CI failing on what it approved.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := openProject(cmd.Context(), flags)
			if err != nil {
				return err
			}
			defer func() { _ = p.Close() }()
			attempts, err := p.Backend.Attempts(cmd.Context())
			if err != nil {
				return err
			}
			tasks, err := project.Runtime(cmd.Context(), p.Backend)
			if err != nil {
				return err
			}
			m := project.ComputeMetrics(attempts, tasks)
			if asJSON {
				return json.NewEncoder(cmd.OutOrStdout()).Encode(m)
			}
			return writeMetrics(cmd.OutOrStdout(), m)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print JSON")
	return cmd
}

func writeMetrics(w io.Writer, m project.Metrics) error {
	if m.Total.Attempts == 0 {
		_, err := fmt.Fprintln(w, "No attempts recorded yet: orch keeps one row per finished attempt from v0.31 on.")
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "GROUP\tATTEMPTS\tDONE\tFIRST-TRY\tRETRIES/DONE\tCOST/DONE\tSEND-BACK\tFINDINGS FIXED/IGNORED\tCI FAILED AFTER VERIFY\tRAN OTHER MODEL")
	row := func(name string, r project.MetricsRow) {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%d/%d\t%s\t%.2f\t$%.2f\t%s\t%d/%d\t%s\t%d\n", name, r.Attempts, r.DoneTasks, r.Tasks,
			pct(r.FirstAttemptRate, r.DoneTasks), r.RetriesPerDone, r.CostPerDone,
			pct(r.SendBackRate, r.Verified), r.FindingsFixed, r.FindingsIgnored, pct(r.CIFailRate, r.CIAfterVerify), r.ModelMismatches)
	}
	row("total", m.Total)
	for _, r := range m.ByRoute {
		row("route "+r.Key, r)
	}
	for _, r := range m.ByTier {
		key := r.Key
		if key == "" {
			key = "(none)"
		}
		row("tier "+key, r)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if err := writePays(w, m); err != nil || len(m.ByReviewer) == 0 {
		return err
	}
	// The reviewers get their own table: a second writer leaves the widths
	// of the lines above alone, and a reviewer has no task figures to show.
	_, _ = fmt.Fprintln(w)
	tw = tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REVIEWER\tREVIEWED\tSEND-BACK\tFINDINGS FIXED/IGNORED\tCI FAILED AFTER APPROVAL")
	for _, r := range m.ByReviewer {
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%d/%d\t%s\n", r.Key, r.Attempts,
			pct(r.SendBackRate, r.Verified), r.FindingsFixed, r.FindingsIgnored, pct(r.CIFailRate, r.CIAfterVerify))
	}
	return tw.Flush()
}

// writePays is what a finished task of each route cost, all its tasks' attempts
// included (F31), in a table of its own: the lines above stay as they were.
func writePays(w io.Writer, m project.Metrics) error {
	if _, err := fmt.Fprintln(w); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ROUTE\tHANDED OVER\tCOST/FINISHED\tAGENT TIME/FINISHED\tUNPRICED ATTEMPTS")
	row := func(name string, r project.MetricsRow) {
		cost, spent := "-", "-"
		if r.DoneTasks > 0 {
			cost = fmt.Sprintf("$%.2f", r.CostPerFinished)
			spent = time.Duration(r.AgentSPerFinished * float64(time.Second)).Round(time.Second).String()
		}
		_, _ = fmt.Fprintf(tw, "%s\t%d\t%s\t%s\t%d\n", name, r.HandedOver, cost, spent, r.UnpricedAttempts)
	}
	row("total", m.Total)
	for _, r := range m.ByRoute {
		row("route "+r.Key, r)
	}
	return tw.Flush()
}

// pct is rate as a percentage, or "-" when nothing was counted.
func pct(rate float64, of int) string {
	if of == 0 {
		return "-"
	}
	return fmt.Sprintf("%.0f%% of %d", rate*100, of)
}
