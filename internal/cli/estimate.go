package cli

import (
	"fmt"
	"io"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/estimate"
	"github.com/Guria-Studio/orch/internal/model"
)

// newEstimateCmd is `orch estimate`: what the next `orch run` would dispatch,
// cost and take, from this project's past attempts (#357).
func newEstimateCmd(flags *projectFlags) *cobra.Command {
	var (
		asJSON   bool
		only     string
		maxTasks int
		small    bool
	)
	cmd := &cobra.Command{
		Use:   "estimate",
		Short: "Tasks, cost and time the next `orch run` would take, before it starts",
		Long: "Estimate the next run: the tasks it would dispatch (todo tasks whose\n" +
			"dependencies are done or get done during the run), their cost per backend and\n" +
			"the wall time with concurrency.global_max slots. Each task costs the median of\n" +
			"this project's past attempts on its model (else on any model, else a stated\n" +
			"default), times the attempts a task has taken here on average.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			ctx := cmd.Context()
			p, err := openProject(ctx, flags)
			if err != nil {
				return withExitCode(1, err)
			}
			defer func() { _ = p.Close() }()
			e, err := p.Estimate(ctx, only, maxTasks)
			if small && err == nil {
				var tasks []model.Task
				if tasks, err = p.Tasks(ctx); err == nil {
					e, err = p.EstimateSmallTasks(ctx, tasks, only, maxTasks, nil)
				}
			}
			if err != nil {
				return withExitCode(1, err)
			}
			if asJSON {
				return printCompactJSON(cmd.OutOrStdout(), e)
			}
			printEstimate(cmd.OutOrStdout(), e)
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print the estimate as JSON")
	cmd.Flags().StringVar(&only, "only", "", "As `orch run --only`: only tasks whose id matches this glob")
	cmd.Flags().BoolVar(&small, "small", false, "As `orch run --small`: only tasks of a small route")
	cmd.Flags().IntVar(&maxTasks, "max-tasks", 0, "As `orch run --max-tasks`: at most this many tasks; 0 means no limit")
	return cmd
}

func printEstimate(w io.Writer, e estimate.Estimate) {
	for _, l := range e.Lines() {
		if l != "" {
			_, _ = fmt.Fprintln(w, l)
		}
	}
}
