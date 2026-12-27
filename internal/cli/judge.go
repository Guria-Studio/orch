package cli

// `orch judge`: the person's own choice of the optional judge (ARCH 009), for
// this project folder, kept under ~/.orch. A server's project is set up with
// these.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/judge"
)

const destinations = "openrouter|typesafe|own|9router"

// judgeProject is the project's folder and what its config suggests.
func judgeProject(flags *projectFlags) (root string, cfg config.Config, err error) {
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return "", cfg, err
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		// It may quote the project's file.
		return "", cfg, fmt.Errorf("config: %s", approvals.Printable(err.Error()))
	}
	return paths.Root, res.Config, nil
}

func currentJudge(c *cobra.Command, flags *projectFlags) (judge.Current, error) {
	root, cfg, err := judgeProject(flags)
	if err != nil {
		return judge.Current{}, err
	}
	suggested := cfg.Verify.Judge
	return judge.Resolve(c.Context(), root, suggested.Destination, suggested.Model)
}

func newJudgeCmd(flags *projectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "judge",
		Short: "Your optional judge: a small model's opinion on each finished change",
		Long: "Choose, for this project folder and for yourself, the optional judge: where it\n" +
			"is asked and with which model. It blocks nothing. Nothing is sent until you also\n" +
			"run orch approve judge.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	sub := func(use, short string, args cobra.PositionalArgs, run func(*cobra.Command, []string) error) *cobra.Command {
		one := &cobra.Command{
			Use: use, Short: short, Args: args,
			RunE: func(c *cobra.Command, args []string) error {
				if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
					return errors.New("orch judge is for a person: ORCH_TASK_ID is set, so this is a task's agent")
				}
				return run(c, args)
			},
		}
		cmd.AddCommand(one)
		return one
	}

	var model, address string
	use := sub("use <"+destinations+">", "Choose the judge for this project and turn it on", cobra.ExactArgs(1),
		func(c *cobra.Command, args []string) error {
			root, _, err := judgeProject(flags)
			if err != nil {
				return err
			}
			if err := judge.Use(c.Context(), root, args[0], model, address); err != nil {
				return err
			}
			return printJudge(c, flags, false)
		})
	use.Flags().StringVar(&model, "model", "", "model id; the destination's first when empty")
	use.Flags().StringVar(&address, "address", "", "address of own or 9router")

	turn := func(on bool) func(*cobra.Command, []string) error {
		return func(c *cobra.Command, _ []string) error {
			root, cfg, err := judgeProject(flags)
			if err != nil {
				return err
			}
			suggested := cfg.Verify.Judge
			if err := judge.SetOn(c.Context(), root, on, suggested.Destination, suggested.Model); err != nil {
				return err
			}
			return printJudge(c, flags, false)
		}
	}
	sub("on", "Turn the judge on for this project", cobra.NoArgs, turn(true))
	sub("off", "Turn it off; the choice, key and approval are kept", cobra.NoArgs, turn(false))

	var remove bool
	key := sub("key <"+destinations+">", "Set your key for a destination, typed without echo or piped", cobra.ExactArgs(1),
		func(c *cobra.Command, args []string) error { return judgeKey(c, args[0], remove) })
	key.Flags().BoolVar(&remove, "remove", false, "remove the key")

	var testModel string
	test := sub("test ["+destinations+"]", "Ask a built-in example; sends nothing of the project", cobra.MaximumNArgs(1),
		func(c *cobra.Command, args []string) error { return judgeTest(c, flags, args, testModel) })
	test.Flags().StringVar(&testModel, "model", "", "model id to test instead of the chosen one")

	var asJSON bool
	status := sub("status", "Show your judge for this project; never the key", cobra.NoArgs,
		func(c *cobra.Command, _ []string) error { return printJudge(c, flags, asJSON) })
	status.Flags().BoolVar(&asJSON, "json", false, "machine readable")
	return cmd
}

func printJudge(c *cobra.Command, flags *projectFlags, asJSON bool) error {
	now, err := currentJudge(c, flags)
	if err != nil {
		return err
	}
	s := judge.Configured{
		Destination: now.Choice.Destination, Model: now.Choice.Model, URL: now.Access.URL,
		On: now.Choice.On, Approved: now.Approved, KeySet: now.Access.Key != "",
	}
	out := c.OutOrStdout()
	if asJSON {
		return printCompactJSON(out, s)
	}
	if s.Destination == "" {
		_, err := fmt.Fprintf(out, "judge: off, nothing chosen (orch judge use <%s>)\n", destinations)
		return err
	}
	yes := map[bool]string{true: "yes", false: "no"}
	state := map[bool]string{true: "on", false: "off"}[s.On]
	_, cfg, err := judgeProject(flags)
	if err != nil {
		return err
	}
	asked := cfg.Verify.Judge
	limits := now.Limits(judge.Limits{ContextTokens: asked.ContextTokens, TimeoutS: asked.TimeoutS, MaxRequests: asked.MaxRequests})
	_, err = fmt.Fprintf(out, "judge: %s\ndestination: %s\nmodel: %s\naddress: %s\nkey set: %s\napproved: %s\nlimits: %s\n",
		state, s.Destination, approvals.Printable(s.Model), approvals.Printable(s.URL), yes[s.KeySet], yes[s.Approved], limits)
	if err != nil || !s.On {
		return err
	}
	var off []string
	if !cfg.Verify.Enabled {
		off = append(off, "verify.enabled")
	}
	if !cfg.Dispatch.WorktreeMode {
		off = append(off, "dispatch.worktree_mode")
	}
	if len(off) > 0 {
		_, err = fmt.Fprintf(out, "will not run: %s off in config.yaml\n", strings.Join(off, " and "))
	}
	return err
}

// judgeKey reads the key from the terminal without echo, or from stdin. It is
// never an argument.
func judgeKey(c *cobra.Command, destination string, remove bool) error {
	path, err := judge.Path()
	if err != nil {
		return err
	}
	if _, ok := judge.Info(destination); !ok {
		return fmt.Errorf("the destination is one of %s", destinations)
	}
	if remove {
		return judge.RemoveKey(path, destination)
	}
	var key string
	if f, ok := c.InOrStdin().(*os.File); ok && term.IsTerminal(int(f.Fd())) { // #nosec G115 -- a file descriptor fits in an int
		_, _ = fmt.Fprint(c.ErrOrStderr(), "Key (not shown): ")
		b, err := term.ReadPassword(int(f.Fd())) // #nosec G115 -- as above
		_, _ = fmt.Fprintln(c.ErrOrStderr())
		if err != nil {
			return errors.New("the key could not be read")
		}
		key = string(b)
	} else {
		line, err := bufio.NewReader(c.InOrStdin()).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return errors.New("the key could not be read")
		}
		key = line
	}
	if err := judge.SetKey(path, destination, strings.TrimSpace(key)); err != nil {
		return err
	}
	_, err = fmt.Fprintln(c.OutOrStdout(), "key saved")
	return err
}

func judgeTest(c *cobra.Command, flags *projectFlags, args []string, model string) error {
	now, err := currentJudge(c, flags)
	if err != nil {
		return err
	}
	destination := now.Choice.Destination
	if len(args) == 1 && args[0] != destination {
		destination = args[0]
		if model == "" {
			model = judge.DefaultModel(destination)
		}
	}
	if model == "" {
		model = now.Choice.Model
	}
	if err := approvals.ValidJudge(destination, model); err != nil {
		return err
	}
	path, err := judge.Path()
	if err != nil {
		return err
	}
	person, err := judge.Load(path)
	if err != nil {
		return err
	}
	res := judge.Test(c.Context(), destination, model, person.Access(destination))
	if res.Failure != "" {
		return fmt.Errorf("the judge did not answer: %s", res.Failure)
	}
	out := c.OutOrStdout()
	for _, a := range res.Answers {
		if _, err := fmt.Fprintf(out, "%s %s (p=%.2f)\n", a.Text, a.Answer, a.P); err != nil {
			return err
		}
	}
	return nil
}

func approveJudge(c *cobra.Command, flags *projectFlags, revoke bool) error {
	root, _, err := judgeProject(flags)
	if err != nil {
		return err
	}
	out := c.OutOrStdout()
	if revoke {
		if err := judge.Revoke(root); err != nil {
			return err
		}
		_, err := fmt.Fprintln(out, "revoked: nothing is sent for this project")
		return err
	}
	now, err := currentJudge(c, flags)
	if err != nil {
		return err
	}
	if now.Choice.Destination == "" || now.Access.URL == "" {
		return judge.Approve(now) // says what is missing
	}
	origin := "none"
	if now.Origin != "" {
		origin = approvals.Printable(now.Origin)
	}
	_, _ = fmt.Fprintf(out, "Project: %s\nOrigin:  %s\n\n%s\n\n", approvals.Printable(now.Folder), origin,
		approvals.JudgeSentence(now.Choice.Destination, now.Choice.Model, now.Access.URL))
	if err := saidYes(c); err != nil {
		return err
	}
	if err := judge.Approve(now); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "approved, and on")
	return err
}
