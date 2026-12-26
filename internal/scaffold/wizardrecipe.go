package scaffold

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/model"
)

// The wizard's questions about F31's recipes. Applying one is internal/recipe's,
// which imports this package: here there is only what the person is asked.

// openRouterPrefix is how opencode names OpenRouter's models.
const openRouterPrefix = "openrouter/"

// recipeCLI is the CLI whose model the recipe asks for, "" for Simple.
func recipeCLI(recipe string) model.Backend {
	switch recipe {
	case "economic":
		return model.BackendOpencode
	case "own":
		return model.BackendPi
	}
	return ""
}

// recipe asks how the work is split, and its models. declined is the person
// refusing to go on without them.
func (a *asker) recipe(opts *Options) (declined bool, err error) {
	opts.Recipe = DefaultRecipe
	say := a.io.say
	if !onPath(model.BackendClaude) && !onPath(model.BackendCodex) {
		say("Recipe: simple (economic and own need claude or codex).")
		say("")
		return false, nil
	}
	say("Recipes: who does the work.")
	say("  simple    your claude or codex plan does everything; nothing else to set up")
	say("  economic  small tasks on an OpenRouter model. Needs an OpenRouter key in opencode")
	say("            (`opencode auth login`; check: `opencode models openrouter`) and in Open Code Review")
	say("  own       small tasks on your own model server. Needs the server in pi")
	say("            (check: `pi --list-models`) and its provider in Open Code Review")
	if opts.Recipe, err = a.ask("recipe", DefaultRecipe, []string{"simple", "economic", "own"}, nil); err != nil {
		return false, err
	}
	say("")
	cli := recipeCLI(opts.Recipe)
	if cli == "" {
		return false, nil
	}

	listed := opts.Models[cli]
	need, login := 1, "add your server to pi's `models.json`, or log in with `/login` inside pi"
	if cli == model.BackendOpencode {
		// One to do the work and another to review it.
		need, login = 2, "log in with `opencode auth login`"
		listed = slices.DeleteFunc(slices.Clone(listed), func(m string) bool { return !strings.HasPrefix(m, openRouterPrefix) })
	}
	if len(listed) < need {
		say(fmt.Sprintf("%s lists no model to use: %s, then `orch recipe add %s`.", cli, login, opts.Recipe))
		use, err := a.ask("Use simple instead?", "y", []string{"y", "n"}, nil)
		if err != nil {
			return false, err
		}
		opts.Recipe = DefaultRecipe
		return use != "y", nil
	}
	if opts.RecipeExec, err = a.pick("model for the small tasks", listed); err != nil {
		return false, err
	}

	if cli == model.BackendOpencode {
		var others []string
		for _, m := range listed {
			if m != opts.RecipeExec {
				others = append(others, strings.TrimPrefix(m, openRouterPrefix))
			}
		}
		opts.RecipeReview, err = a.pick("model that reviews", others)
		return false, err
	}
	if opts.OCRProvider, err = a.ask("your server's provider name in Open Code Review's settings", "", nil, nil); err != nil {
		return false, err
	}
	opts.RecipeReview, err = a.ask("model that reviews, as that provider names it", "", nil, func(v string) error {
		if v == opts.RecipeExec || opts.OCRProvider+"/"+v == opts.RecipeExec {
			return errors.New("that model does the work; it would review itself")
		}
		return nil
	})
	return false, err
}

// pick asks for one of options by its number.
func (a *asker) pick(message string, options []string) (string, error) {
	for i, o := range options {
		a.io.say(fmt.Sprintf("  %d) %s", i+1, o))
	}
	n := 0
	_, err := a.ask(message+", by number", "", nil, func(v string) error {
		var cerr error
		if n, cerr = strconv.Atoi(v); cerr != nil || n < 1 || n > len(options) {
			return fmt.Errorf("a number from 1 to %d", len(options))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return options[n-1], nil
}

// sayRecipe is the recipe's lines of the summary.
func sayRecipe(term *WizardIO, opts Options) {
	term.say("  recipe           " + opts.Recipe)
	if recipeCLI(opts.Recipe) != "" {
		term.say("  small tasks      " + opts.RecipeExec)
		term.say("  reviewer         Open Code Review with " + opts.RecipeReview)
		term.say("  after init: `orch approve ocr`. Until OCR is set up and approved, another AI reviews every task.")
		return
	}
	term.say("  review           " + whoReviews(opts.Template))
}

// whoReviews is who reads a task's work before its pull request, under Simple.
func whoReviews(template string) string {
	var cfg struct {
		Verify struct {
			Enabled bool `yaml:"enabled"`
		} `yaml:"verify"`
	}
	raw, err := configFor(template)
	// A config with no verify block gets the packaged one (writer.verify).
	if err == nil && !reVerifyBlock.Match(raw) {
		raw, err = packagedDefault("config.yaml")
	}
	if err == nil {
		err = yaml.Unmarshal(raw, &cfg)
	}
	if err != nil || !cfg.Verify.Enabled {
		return "off: this template turns verify off"
	}
	var installed []string
	for _, b := range ci.ReviewBackends {
		if onPath(b) {
			installed = append(installed, string(b))
		}
	}
	switch len(installed) {
	case 0:
		return "nobody reviews: no CLI that can review is installed"
	case 1:
		return "nobody reviews what " + installed[0] + " writes: a CLI never reviews its own work"
	}
	return "another one of " + strings.Join(installed, ", ") + " reviews each task; never the one that wrote it"
}
