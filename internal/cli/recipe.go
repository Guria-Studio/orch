package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/recipe"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// recipeFlags are what `orch init` and `orch recipe add` take besides the
// recipe's name.
type recipeFlags struct {
	exec, review, ocrProvider, workBranch string
}

func (f *recipeFlags) register(cmd *cobra.Command) {
	cmd.Flags().StringVar(&f.exec, "exec", "",
		"Recipe: the model that does the small tasks, as `orch recipe models` lists it")
	cmd.Flags().StringVar(&f.review, "review", "",
		"Recipe: the model that reviews, as its Open Code Review provider names it")
	cmd.Flags().StringVar(&f.ocrProvider, "ocr-provider", "",
		"Recipe: the provider's name in Open Code Review's settings (needed by own; economic uses openrouter)")
	cmd.Flags().StringVar(&f.workBranch, "work-branch", "",
		"Recipe: the local branch finished tasks land on; default "+recipe.DefaultWorkBranch)
}

func (f recipeFlags) given() bool {
	return f.exec != "" || f.review != "" || f.ocrProvider != "" || f.workBranch != ""
}

// recipeRequest is the recipe opts holds, "" being Simple.
func recipeRequest(opts scaffold.Options) recipe.Request {
	name := recipe.Name(opts.Recipe)
	if name == "" {
		name = recipe.Default
	}
	return recipe.Request{
		Recipe: name, Exec: opts.RecipeExec, Review: opts.RecipeReview,
		OCRProvider: opts.OCRProvider, WorkBranch: opts.WorkBranch,
		Installed: router.OnPath, Lists: opts.Models,
	}
}

// printRecipeReport says each key the recipe set and left.
func printRecipeReport(out io.Writer, name recipe.Name, rep recipe.Report) {
	_, _ = fmt.Fprintf(out, "\nRecipe %s:\n", name) // as printInitResult
	for _, k := range rep.Keys {
		verb := "left"
		if k.Set {
			verb = "set "
		}
		line := "  " + verb + "  " + k.Name
		if k.Note != "" {
			line += " — " + k.Note
		}
		_, _ = fmt.Fprintln(out, line)
	}
	for _, n := range rep.Notes {
		_, _ = fmt.Fprintln(out, "! "+n)
	}
}

func newRecipeCmd(flags *projectFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "recipe",
		Short: "Split the work between a planner and a cheaper model",
		Long: "A recipe is a one-time write of ordinary settings: simple (your claude or codex plan does " +
			"everything, what `orch init` writes), economic (small tasks on an OpenRouter model through opencode) " +
			"and own (small tasks on your own server through pi). No file records which one was used.",
	}
	cmd.AddCommand(newRecipeAddCmd(flags), newRecipeModelsCmd())
	return cmd
}

func newRecipeAddCmd(flags *projectFlags) *cobra.Command {
	var f recipeFlags
	cmd := &cobra.Command{
		Use:   "add economic|own",
		Short: "Apply a recipe to this project",
		Long: "Apply a recipe to this project. Only values that are still orch's own are replaced; " +
			"each key is printed as set or left.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if args[0] != string(recipe.Economic) && args[0] != string(recipe.Own) {
				return withExitCode(2, fmt.Errorf("no recipe %q to add: economic or own", args[0]))
			}
			paths, err := resolveAndValidate(flags)
			if err != nil {
				return err
			}
			opts := scaffold.Options{Recipe: args[0], RecipeExec: f.exec, RecipeReview: f.review,
				OCRProvider: f.ocrProvider, WorkBranch: f.workBranch}
			opts.Models, _ = scaffold.DiscoverModelsPatiently(scaffold.WithDir(cmd.Context(), paths.Root), router.OnPath)
			req := recipeRequest(opts)
			req.Root = paths.Root
			if err := recipe.Check(req); err != nil {
				return withExitCode(2, err)
			}
			rep, err := recipe.Apply(req)
			if err != nil {
				return err
			}
			printRecipeReport(cmd.OutOrStdout(), req.Recipe, rep)
			return nil
		},
	}
	f.register(cmd)
	return cmd
}

type piModel struct {
	ID      string `json:"id"`
	Context string `json:"context"`
}

// recipeModels is `orch recipe models --json`: a CLI that is missing or gives
// no list is absent, with its line in errors.
type recipeModels struct {
	Opencode []string  `json:"opencode,omitempty"`
	Pi       []piModel `json:"pi,omitempty"`
	Errors   []string  `json:"errors"`
}

func readRecipeModels(ctx context.Context) recipeModels {
	got := recipeModels{Errors: []string{}}
	for _, b := range []model.Backend{recipe.Executor(recipe.Economic), recipe.Executor(recipe.Own)} {
		ids, contexts, err := listedModels(ctx, b)
		switch {
		case err != nil:
			got.Errors = append(got.Errors, err.Error())
		case b == model.BackendPi:
			for _, id := range ids {
				got.Pi = append(got.Pi, piModel{ID: id, Context: contexts[id]})
			}
		default:
			got.Opencode = ids
		}
	}
	return got
}

// listedModels is what b's own list command says, with pi's context column.
func listedModels(ctx context.Context, b model.Backend) ([]string, map[string]string, error) {
	if !router.OnPath(b) {
		return nil, nil, fmt.Errorf("%s is not installed", b)
	}
	out, err := scaffold.ModelListOutput(ctx, b)
	if err != nil {
		return nil, nil, err
	}
	p, err := providers.Get(b)
	if err != nil {
		return nil, nil, err
	}
	var ids []string
	if l, ok := p.(providers.ModelLister); ok {
		ids = l.ParseModels(out)
	}
	if ids = recipe.Models(b, ids); len(ids) == 0 {
		return nil, nil, recipe.NoModel(b)
	}
	return ids, providers.PiContexts(out), nil
}

func newRecipeModelsCmd() *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "models",
		Short: "List the models the economic and own recipes can use",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			got := readRecipeModels(cmd.Context())
			out := cmd.OutOrStdout()
			if asJSON {
				return json.NewEncoder(out).Encode(got)
			}
			var lines []string
			for _, m := range got.Opencode {
				lines = append(lines, "opencode  "+m)
			}
			for _, m := range got.Pi {
				lines = append(lines, "pi        "+m.ID+"  (context "+m.Context+")")
			}
			for _, e := range got.Errors {
				lines = append(lines, "! "+e)
			}
			_, err := fmt.Fprintln(out, strings.Join(lines, "\n"))
			return err
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "JSON: {opencode: [...], pi: [{id, context}], errors: [...]}")
	return cmd
}
