package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/term"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/hooks"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// approveAtTerminal reports whether a person can be reading what `orch
// approve` shows and typing its answer: both ends are a terminal. A variable
// so a test can stand in for the person.
var approveAtTerminal = func(in io.Reader, out io.Writer) bool {
	isTerm := func(v any) bool {
		f, ok := v.(*os.File)
		return ok && term.IsTerminal(int(f.Fd())) // #nosec G115 -- a file descriptor fits in an int
	}
	return isTerm(in) && isTerm(out)
}

// newApproveCmd is the one way, with the IDE's window, to write the personal
// file. It has no flag on purpose: nothing skips the question.
func newApproveCmd(flags *projectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "approve",
		Short: "Approve, for yourself on this machine, what a project or your hooks may do",
		Long: "Approve, for yourself on this machine, what may leave it or run on it.\n\n" +
			"It shows what you approve and waits for `yes` typed in a terminal. It\n" +
			"refuses with no terminal and inside a task (ORCH_TASK_ID). The approval\n" +
			"goes to ~/.orch/approvals.json, never into a project. This stops accidents\n" +
			"and a cloned project's settings, not a hostile agent running as your user.",
		// Only so that a mistyped subcommand is an error and not the help.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	sub := func(use, short string, run func(*cobra.Command, []string) error) *cobra.Command {
		one := &cobra.Command{
			Use: use, Short: short, Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, args []string) error {
				if _, inTask := os.LookupEnv("ORCH_TASK_ID"); inTask {
					return errors.New("orch approve is for a person: ORCH_TASK_ID is set, so this is a task's agent")
				}
				if !approveAtTerminal(c.InOrStdin(), c.OutOrStdout()) {
					return errors.New("orch approve asks a person: run it in a terminal")
				}
				return run(c, args)
			},
		}
		cmd.AddCommand(one)
		return one
	}
	var revoke bool
	judgeCmd := sub("judge", "Let the judge send this project's changes to your destination", func(c *cobra.Command, _ []string) error {
		return approveJudge(c, flags, revoke)
	})
	judgeCmd.Flags().BoolVar(&revoke, "revoke", false, "remove this project's approval")
	var acpRevoke, acpLeave bool
	acpCmd := sub("acp <agent>", "Let an ACP agent, run with its command as it is now, work on this project",
		func(c *cobra.Command, args []string) error { return approveACP(c, flags, args[0], acpRevoke, acpLeave) })
	acpCmd.Args = cobra.ExactArgs(1)
	acpCmd.Flags().BoolVar(&acpRevoke, "revoke", false, "remove this project's approval")
	acpCmd.Flags().BoolVar(&acpLeave, "leave", false, "leave the agent unapproved: its tasks wait here")
	acpCmd.MarkFlagsMutuallyExclusive("revoke", "leave")
	sub("ocr", "Let Open Code Review send this project's code to its provider", func(c *cobra.Command, _ []string) error {
		return approveOCR(c, flags)
	})
	sub("origin", "Let orch ask this project's origin, a local path, what the remote has", func(c *cobra.Command, _ []string) error {
		return approveOrigin(c, flags)
	})
	sub("hooks", "Let the hooks of ~/.orch/hooks.yaml run, as they are now", func(c *cobra.Command, _ []string) error {
		return approveHooks(c, flags)
	})
	return cmd
}

// saidYes asks for `yes`, and nothing else counts.
func saidYes(c *cobra.Command) error {
	if _, err := fmt.Fprint(c.OutOrStdout(), "Type yes to approve: "); err != nil {
		return err
	}
	line, err := bufio.NewReader(c.InOrStdin()).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if strings.TrimRight(line, "\r\n") != "yes" {
		return errors.New("not approved: nothing was written")
	}
	return nil
}

func approveOCR(c *cobra.Command, flags *projectFlags) error {
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return err
	}
	res, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		// It may quote the project's file.
		return fmt.Errorf("config: %s", approvals.Printable(err.Error()))
	}
	v := res.Config.Verify
	if v.ReviewModel == "" {
		return errors.New("this project names no model: set verify.review_model (an OpenRouter model id) " +
			"next to verify.reviewer: ocr")
	}
	if err := approvals.ValidOCR(v.OCRProvider, v.ReviewModel); err != nil {
		return err
	}
	key, err := approvals.ProjectKey(paths.Root)
	if err != nil {
		return err
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	file, err := approvals.Load(path)
	if err != nil {
		return err
	}
	origin, err := approvals.Origin(c.Context(), key)
	if err != nil {
		return err
	}

	shownOrigin := "none"
	if origin != "" {
		shownOrigin = approvals.Printable(origin)
	}
	out := c.OutOrStdout()
	_, _ = fmt.Fprintf(out, "Project: %s\nOrigin:  %s\n\n%s\n\n",
		approvals.Printable(key), shownOrigin, approvals.OCRSentence(v.OCRProvider, v.ReviewModel))
	if v.Reviewer != "ocr" {
		_, _ = fmt.Fprint(out, "verify.reviewer is not ocr, so nothing is sent until it is.\n\n")
	}
	if file.OCRApproved(key, origin, v.OCRProvider, v.ReviewModel) {
		_, _ = fmt.Fprintln(out, "Already approved.")
		return nil
	}
	_, _ = fmt.Fprintln(out, "It holds for this folder until the origin, the provider or the model changes.")
	if err := saidYes(c); err != nil {
		return err
	}
	entry := approvals.OCR{Origin: origin, Provider: v.OCRProvider, Model: v.ReviewModel}
	if err := approvals.ApproveOCR(path, key, entry, time.Now()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Approved.")
	return err
}

func approveOrigin(c *cobra.Command, flags *projectFlags) error {
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return err
	}
	key, err := approvals.ProjectKey(paths.Root)
	if err != nil {
		return err
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	url, origin, self := worktree.NewManager(paths.Root, false).Origin()
	switch {
	case origin.ID == "":
		return errors.New("this project has no origin")
	case self:
		return errors.New("origin is this repository itself: it cannot answer for a remote")
	case !origin.Local:
		return errors.New("origin is not a local path: orch asks it as it is")
	}
	_, _ = fmt.Fprintf(c.OutOrStdout(), "Project: %s\nOrigin:  %s\n\norch will take this folder's answer for what the remote has: "+
		"what it holds is not reviewed again.\nIt holds for this project until the origin changes.\n\n",
		approvals.Printable(key), approvals.Printable(url))
	if err := saidYes(c); err != nil {
		return err
	}
	if err := approvals.ApproveOrigin(path, key, origin.ID, time.Now()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(c.OutOrStdout(), "Approved.")
	return err
}

func approveHooks(c *cobra.Command, flags *projectFlags) error {
	paths, err := config.ResolvePaths(flags.root, flags.id, flags.configPath)
	if err != nil {
		return err
	}
	hooksPath, err := hooks.Path()
	if err != nil {
		return err
	}
	path, err := approvals.Path()
	if err != nil {
		return err
	}
	out := c.OutOrStdout()
	list, warnings := hooks.Load(hooksPath)
	for _, w := range warnings {
		_, _ = fmt.Fprintln(out, "warning: "+w)
	}
	if len(list) == 0 {
		_, _ = fmt.Fprintf(out, "No hooks in %s.\n", approvals.Printable(hooksPath))
		if len(warnings) > 0 {
			return errors.New("nothing to approve")
		}
		return nil
	}
	// Before asking: what a run would not count is not to be written.
	if err := approvals.OutsideEnclosing(path, paths.Root); err != nil {
		return err
	}
	file, err := approvals.Load(path)
	if err != nil {
		return err
	}

	var waiting []string
	for i, h := range list {
		// The hash of what is shown: a script changed while the person
		// reads is not what they approve.
		hash, err := h.Hash()
		if err != nil {
			return fmt.Errorf("hook %d: %s", i+1, approvals.Printable(err.Error()))
		}
		state := "approved"
		switch {
		case file.HookApproved(hash):
		case hooks.Gone(h.Command[0]):
			state = "not run: program not there"
		default:
			state = "new or changed"
			waiting = append(waiting, hash)
		}
		_, _ = fmt.Fprintf(out, "Hook %d: %s\n  events:  %s\n  command: %s\n  timeout: %ds\n",
			i+1, state, strings.Join(h.Events, ", "), quoted(h.Command), h.TimeoutS)
		if files := approvals.HookFiles(h.Command); len(files) > 0 {
			_, _ = fmt.Fprintf(out, "  covers the content of: %s\n", quoted(slices.Compact(files)))
		}
	}
	if len(waiting) == 0 {
		_, _ = fmt.Fprintln(out, "\nNothing to approve.")
		return nil
	}
	_, _ = fmt.Fprintf(out, "\n%d to approve. They will run as you, with your environment.\n"+
		"A script named by a relative path, and the files a script calls, are not covered.\n", len(waiting))
	if err := saidYes(c); err != nil {
		return err
	}
	if err := approvals.ApproveHooks(path, paths.Root, waiting, time.Now()); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Approved.")
	return err
}

// quoted shows each element apart, with no control character left raw.
func quoted(argv []string) string {
	out := make([]string, len(argv))
	for i, a := range argv {
		if approvals.Printable(a) == a {
			out[i] = strconv.Quote(a)
		} else {
			out[i] = strconv.QuoteToASCII(a)
		}
	}
	return strings.Join(out, " ")
}
