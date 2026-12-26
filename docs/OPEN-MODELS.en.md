# Open models with orch

orch is a program that takes a list of tasks and gives each one to an AI coding
program on your computer. This guide is about letting a cheaper, open model do
the small tasks. You do not need to have used orch before.

To install orch and to learn what a task, a route and a run are, read the first
sections of the [manual](MANUAL.en.md). Here you need:

- orch installed;
- a folder that is a git repository with at least one commit;
- `claude` or `codex` installed and logged in. The *Economic* and *Own* recipes
  are refused without one of them: the big tasks need somewhere to go.

## The three recipes

A recipe is a one-time write of ordinary settings. Nothing records which one you
chose, so you change any piece where it lives. The details are in
[CONFIG.md, *Recipes*](CONFIG.md#recipes-f31).

| Recipe | Who does the small tasks | Who reviews | What it costs | Where your code goes |
|---|---|---|---|---|
| **Simple** | Claude or Codex, as the big ones | another installed AI program; with only one, nobody | your Claude or Codex plan | to the company behind each program you use |
| **Economic** | an OpenRouter model, through [opencode](https://opencode.ai/docs/providers) | [Open Code Review](https://github.com/alibaba/open-code-review) (`ocr`) | your plan for the big tasks, and OpenRouter per token for the small ones and the reviews | also to OpenRouter and the company that serves the model |
| **Own** | a model on your own server, through [pi](https://github.com/earendil-works/pi) | Open Code Review | your plan for the big tasks, your server's hours, and the reviewer if it is paid | also to your server, and to the reviewer's provider |

Both the program that does a task and Open Code Review send your code to the
provider of their model. What `ocr` is sent is described in
[CONFIG.md, *Open Code Review*](CONFIG.md#open-code-review-reviewer-ocr).

## Simple

In your project's folder:

```sh
orch init
orch doctor
orch run
```

`orch init` asks a few questions; `simple` is the recipe it proposes. A task is
never reviewed by the program that wrote it, so reviews need a second one of
`claude`, `codex`, `gemini` or `opencode`.

## Economic

### 1. An OpenRouter key with a credit limit

Create a key at [openrouter.ai](https://openrouter.ai) and **give it a credit
limit**. OpenRouter lets one key have a limit that resets daily, weekly or
monthly ([their limits page](https://openrouter.ai/docs/api/reference/limits)).
orch cannot check that your key has one, and it does not count what the reviewer
spends.

### 2. Give the key to opencode

[opencode's documentation](https://opencode.ai/docs/providers) says to connect an
OpenRouter account or to set `OPENROUTER_API_KEY`. To connect it:

```sh
opencode auth login
```

Check it:

```sh
opencode models
orch recipe models
```

It is right when both list models that start with `openrouter/`:

```
opencode  openrouter/deepseek/deepseek-v3.2
opencode  openrouter/qwen/qwen3-coder
```

An application opened from the Finder does not see a key that is only exported in
your shell's startup file. A key saved by `opencode auth login` is not affected.

### 3. Set the project up

A new project:

```sh
orch init --recipe economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```

A project that already uses orch:

```sh
orch recipe add economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```

Each setting is printed as `set` or `left`:

```
Recipe economic:
  set   model_router.yaml claude/sonnet — plans and closes
  set   model_router.yaml opencode/qwen3-coder — does the small tasks
  set   verify.review_model
  set   budgets.yaml conservative.opencode — 20000000 tokens a day
```

On an existing project, only settings still as orch wrote them are replaced, and
some lines say what to set by hand. On a new project the small tasks land on a
local branch, `orch/work` (see *Where the work goes*).

The budget of 20 million tokens a day is a ceiling for orch, not for your money:
orch stops starting new tasks at a share of it (70% in the preset you get). Your
limit on the key is what protects the money.

### 4. Set up the reviewer

Install `ocr` 1.15.1 or newer
([how to install it](https://github.com/alibaba/open-code-review)), for example:

```sh
brew install open-code-review
```

orch uses `ocr` settings of its own, not the ones you may already have. Give them
your key and test it:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
```

`ocr llm test` sends a short conversation to the model set in those settings, so
it can cost money. If it prints an error, fix that first.

Then, in your project's folder, approve what will be sent:

```sh
orch approve ocr
```

It shows the folder, where it was cloned from, and this sentence, then waits for
you to type `yes`:

```
Open Code Review will send this project's code to OpenRouter (model deepseek/deepseek-v3.2).
```

**Until you approve it, or when `ocr` is missing or fails**, another installed
program reviews in its place and spends its quota; the task says why `ocr` did
not run. orch cannot approve it for you.

`orch run` says at its start where Open Code Review sends the code, or that you
still have to run `orch approve ocr`. `orch doctor` says which is missing: the
program, the key or the approval.

## Own

### 1. A server with a key

Run your model on a server that speaks the OpenAI API and **asks for a key**. A
server reachable from the internet with no key can be used by anyone who finds
it.

### 2. Tell pi about it

pi reads servers from `~/.pi/agent/models.json`
([how to](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/models.md#configure-a-compatible-endpoint)).
Replace the address, the model's id and the context size with yours:

```json
{
  "providers": {
    "myserver": {
      "baseUrl": "https://models.example.com/v1",
      "api": "openai-completions",
      "models": [{ "id": "qwen3-coder", "contextWindow": 32768 }]
    }
  }
}
```

Then give pi the key: inside `"myserver"`, add the field `apiKey`. Do not write
the key itself there. Write `$MY_SERVER_KEY` to take it from an environment
variable of that name, or `!` followed by a command whose output is the key, such
as `!cat ~/.config/myserver/key`.

Declare `contextWindow` too: pi assumes 128000 when you do not, and a smaller
server then gets more than it can hold.

Check it:

```sh
pi --list-models
orch recipe models
```

It is right when your model is listed with its context size:

```
pi        myserver/qwen3-coder  (context 32K)
```

### 3. Choose the reviewer, and set the project up

The reviewer cannot be the model that does the task. If your server has only one
model, review with OpenRouter (`--ocr-provider openrouter` and an OpenRouter
model in `--review`, with the key and limit of the Economic recipe). To review on
your own server with a second model:

```sh
orch init --recipe own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```

On a project that already uses orch, write `orch recipe add own` with the same
flags.

Open Code Review keeps its own list of providers. Add your server to it under the
same name you gave in `--ocr-provider`, then test and approve:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
orch approve ocr
```

Without the approval, another installed program reviews, as in *Economic*.

### 4. Check it

```sh
orch doctor
```

It warns when a server at a public address lists its models to anyone without a
key, and when a small pi task would be given the context size that pi assumes.
While a run is going, orch asks your server for its models before giving it a
task; if it does not answer, the tasks that need it wait and lose no attempt
([CONFIG.md](CONFIG.md), *`server`*).

## Both together

Set the project up with *Economic*, then add *Own*:

```sh
orch recipe add own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```

The second recipe adds its small route and its limits. The reviewer's settings
stay as the first one left them, and it says so:

```
  left  verify.reviewer — verify.reviewer is already ocr: the review's settings stay
  set   concurrency.per_provider.pi
```

## Check every step before a run

| Step | Command | It is right when |
|---|---|---|
| The programs see the models | `orch recipe models` | your model is in the list |
| The project is in order | `orch doctor` | no check is marked `error`, and the end does not say *Not ready* |
| The reviewer answers | `OCR_HOME="$HOME/.orch/ocr" ocr llm test` | it prints no error |
| The reviewer is approved | `orch approve ocr` | you typed `yes` |

`orch run` also warns, before it starts, of a program that is not installed or a
model its program does not list, and goes on:

```
warning: pi/qwen3-coder: pi does not list myserver/qwen3-coder — no key in this environment, or the model is gone
```

If `orch doctor` says claude agents will be refused orch's tools, run
`orch claude-permissions`, which shows the rules and asks before it writes them.

## Small tasks only, or for a limited time

```sh
orch run --small
orch run --stop-after 2h
```

`--small` starts only the tasks whose route has `task_size: small`, the ones for
the open model. The others, and what depends on them, wait, and the run names
them when it ends. `--stop-after` starts nothing new after that long; what is
already running finishes. You can use both together.

In the desktop app, both are in the *Before the run* sheet that opens before a
run starts, as *Only small tasks* and *Stop starting tasks after (hours)*,
together with what would stop the run.

## Where the work goes, and the pull request

In a new *Economic* or *Own* project, finished tasks are merged into the local
branch `orch/work`. It is not checked out, so your folder does not change while
orch works. Nothing is pushed.

To see what it holds, and then to open one pull request with all of it (on
GitHub, with `gh`; change `main` if that is not your main branch):

```sh
git log --oneline main..orch/work
git push -u origin orch/work
gh pr create --head orch/work --base main
```

## A hook to stop a paid machine

If your server is a machine you pay by the hour, a hook can stop it when a run
ends. A hook is a command of your own that orch runs; it lives on your computer
and you approve it
([CONFIG.md, *hooks.yaml*](CONFIG.md#hooksyaml)).

Write a script that stops your machine with the command your provider documents,
make it executable, and name it in `~/.orch/hooks.yaml` with its full path:

```yaml
hooks:
  - events: [run_ended]
    command: ["/full/path/to/stop-machine.sh"]
    timeout_s: 120
```

Then, at a terminal, in a project:

```sh
chmod +x /full/path/to/stop-machine.sh
orch approve hooks
```

**Set the machine's own idle stop too.** A hook runs only when a run returns: an
orch that is killed, or a computer that sleeps or loses power, runs nothing, and
a run that is waiting for your server has not ended.

## Suggested models

Read on **2026-12-26**. Prices and models change often. **Neither was tried with
orch**: they are a place to start.

| Job | Model | Price read, per million tokens (in / out) |
|---|---|---|
| Small tasks | [`qwen/qwen3-coder`](https://openrouter.ai/qwen/qwen3-coder) | $0.30 / $1.00 |
| Review | [`deepseek/deepseek-v3.2`](https://openrouter.ai/deepseek/deepseek-v3.2) | about $0.26 / $0.38 to $0.80 |

Providers of one model charge different prices; the model's page lists them.

To choose again: run `orch recipe models` for what your program lists, look at
the price, the context size and whether the model calls tools on its page at
[openrouter.ai/models](https://openrouter.ai/models), and after some tasks
compare the routes with:

```sh
orch metrics
```

On your own server, use the best coding model it can hold with a context of the
size you declare.

## Tried / Not tried

| What | State |
|---|---|
| The three recipes write their settings | Tried: orch's tests, and `orch init` against stand-in programs |
| An OpenRouter model doing tasks with the *Economic* recipe, from start to end | Not tried |
| A real model of your own through pi | Not tried |
| Open Code Review with a model on your own server | Not tried |
| A model served from Google Colab (for example on an L4) | Not tried |

## Google Colab

**Not tried, and a grey area.** Colab's
[FAQ](https://research.google.com/colaboratory/faq.html) lists "connecting to
remote proxies" among the things it disallows, and restricts more on runtimes
that are free of charge. Serving a model from Colab to your computer may well be
read as that. Read the FAQ and decide for yourself; this guide gives no steps for
it. The FAQ also says idle runtimes time out.

A machine of your own, or a rented GPU, are the ways this guide describes.
