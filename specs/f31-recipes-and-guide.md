---
type: spec
project_id: orch
phase: 31
version: 0.1
depends_on:
  - docs/CONFIG.md
  - docs/CLI.md
  - docs/SPEC-FORMAT.md
  - desktop/README.md
  - specs/f28-small-tasks.md
  - specs/f29-failures-supervision.md
  - specs/f30-review-e2e-hooks.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Recipes, open models and the guide
---

# F31 — Recipes, open models and the guide

Stage 4 lets another person set orch up alone: three recipes when a project is created,
what the IDE shows about open models, a guide, and the agreed items that no earlier spec
took. It is built **after F28, F29 and F30**: a task that names something of theirs
expects it in the code.

## Decisions for the owner

The tasks are written for the recommendation in each row. **On 2026-12-26 the owner
chose the recommendation in every row.**

| # | Question | Recommendation | What it costs | With the other answer |
|---|---|---|---|---|
| 1 | orch stops `opencode` at 70% of 2 million tokens a day, about 3 or 4 tasks. What does the Economic recipe write? | 20 million a day for `opencode` in that project, and the recipe says: put a credit limit on the OpenRouter key | **orch cannot check that the key has a limit.** Without one, a day of failing tasks spends up to that cap at the model's price | Keep 2 million: the recipe stops after a few tasks. No cap: only the key limits the spend |
| 2 | A small task writes a file that is not in its list. Today only the pull request's text names it, and a local work branch has no pull request | The check fails with the names; the task gets its retry and then goes to Sonnet or Codex. Lockfiles and new test files are allowed | Some good work is sent back | Only show it: nothing is stopped |
| 3 | May the guide explain Colab? | Yes, in a section headed as not tried and as a grey area under Colab's rules, with no tunnel command. Own machine and rented GPU are the documented ways | A reader with Colab units has to find the tunnel step alone | A full Colab walk-through, which would promise what nobody tried |
| 4 | Should a new project's setup come with the Simple recipe already selected? It was not part of what was agreed | Yes: it writes the same files as today, and says who will review | One more line to read when setting up | Nothing preselected: the person has to pick |
| 5 | The agreement says each recipe fixes a cheap reviewer. Simple cannot: no AI reviews its own work, so one fixed reviewer covers only the other's tasks | Simple writes no reviewer: as today, another installed CLI reviews at its default model, and with only one installed nobody does | Reviews in Simple are not cheap, and can be missing | A new key with one cheap model per CLI, about 3 more hours; with one CLI there is still no review |

## Facts

Checked in branch `stage4/spec` at 0f87cec6. Paths are under `internal/` unless said.

1. **`orch init` offers no recipe.** A new project gets `vcs.provider: github`, the base
   branch, a review with no reviewer set, `budgets.yaml` as packaged, and a router that
   is an empty stub plus the routes its sample or template tasks name
   (`scaffold/scaffold.go:197-240`, `:981-1050`). **No packaged router is copied in.** The IDE
   runs it with a name and nothing else
   (`workspace/local/init.go`, `desktop/init.go`).
2. **A CLI says which models it has.** `opencode models` (`providers/models.go:31`) and
   `pi --list-models` (`providers/pi.go:122`); pi lists only providers with a key, with a
   context column. `doctor` already warns on a route whose model is not listed
   (`doctor/routes.go:51`).
3. **A provider with no entry in `budgets.yaml` has no cap** (`budget/gate.go:109-112`).
   The presets give `opencode` and `pi` 2 million tokens a day at 70%
   (`scaffold/defaults/budgets.yaml`).
4. **pi takes a model's context as 128000 when `models.json` does not say** (pi's
   `docs/models-configuration.md`). `apiKey` there may be `$NAME` or `!command`
   (`docs/models.md`, same repository).
5. **A run can be narrowed only by id** (`--only`, `cli/run.go:68`), and the IDE passes no
   option (`desktop/runs.go:76`). Nothing stops a run after some hours.
6. **A clean local merge moves the base in the folder that has it checked out**
   (`worktree/land.go:88-95`): uncommitted changes there can stop it. With the branch
   checked out nowhere, no folder is touched.
7. **The IDE takes only `PATH` and the locale from the login shell**
   (`workspace/local/envprobe.go`): a key exported in `.zshrc` is not there for an app
   opened from Finder.
8. **A task is never reviewed by the provider that wrote it.** The reviewer is then the
   first other installed one of claude, gemini, codex, opencode (`verify/verify.go:592-610`,
   `ci/run.go:65`), without `review_model` (`verify/verify.go:459-462`); with none, the
   task is not reviewed.
9. The metrics of `orch metrics` are already in the IDE (`desktop/frontend/src/delivery.ts`).
   A task's cost counts only when it finishes (`project/metrics.go`), and a model with no
   price is added as 0.
10. OpenRouter lets one key have a credit limit that resets daily, weekly or monthly
    (openrouter.ai/docs/api/reference/limits, read 2026-12-26).

## What the earlier stages left

| Agreed | Where it is now |
|---|---|
| Changes of a merged task | F30.4.T1, T2 |
| Command when a run ends | F30 hooks, `run_ended` |
| 3 hand-overs per run, pause of a dead server, cut, `orch wait` | F29 |
| Review, E2E by moment, delivery by package, line comments | F30 |
| Integration view and final PR command | **this spec**, F31.3 |
| Warning before a run when a key or program is missing | **this spec**, F31.2 |
| Separate folder to integrate in | **this spec**: the work branch is created and not checked out (F31.1.T3), and a run warns when it is (F31.2.T1) |
| Review before starting: cost, time, quota, keys | **this spec**; F28 showed only counts |
| The 2 million cap on an own server; hours limit | **this spec**, F31.1.T1 and F31.2.T3 |
| Run only the small routes | **this spec**, F31.2.T3 |
| Cheap reviewer pinned; local work branch for small tasks | **this spec**, F31.1, in Economic and Own; Simple cannot (decision 5) |
| Declare the real context; a key on an exposed server | **this spec**, F31.2.T2 |
| Cost in "While you were away" | **this spec**, F31.3.T3 |
| Files inside the task's list | **this spec**, F31.3.T4 (decision 2) |
| Auto-send publishes a shared server's reports | Fixed and released, `9b8c5761` (#1041) |

**Left out:**

| Item | Why |
|---|---|
| The judge, even as a script that only records | Optional; put off until there are tasks to compare it with |
| Measurement that picks a model per task type; batches | Put off, and batches discarded: `--small` and a normal run do it |
| Push and pull from the IDE, auto-update, extensions, light theme | Put off in the agreement |
| A badly written task goes back to the planner by itself | A proposal with no decision |
| orch and the IDE in the same version | A release rule, not a task here |
| Stopping the Colab machine when a run dies | A hook cannot: the guide says to set Colab's own idle stop |
| A limit in Colab units | orch cannot read them; `--stop-after` limits hours |

## Decided here

- A recipe **holds no open-model name and no price**. It asks the CLI for its list and the
  person picks. The planner's route is orch's own packaged one, kept only when the CLI
  lists it. A dated suggestion is only in the guide. A model that disappears, the
  reviewer's too, is named before the run (F31.2.T1); nothing switches by itself.
- A recipe is a one-time write of ordinary keys and routes. No new file records "which
  recipe", so every piece is changed where it already lives.
- `orch init` in batch with no `--recipe` writes what it writes today, byte for byte.
- At `orch init` a recipe **is** what init writes: its values replace the packaged or
  template ones. `orch recipe add` on an existing project follows the second table.
- **orch cannot approve OCR for the person.** Economic and Own end by saying: run
  `orch approve ocr`; until then another AI reviews every task and spends its quota.
- orch never reads, writes, asks for or prints a key. "Is the key there?" is answered by
  the CLI's model list. For OCR orch does not ask: its key may be in a variable or in
  OCR's own settings, which orch never opens. A missing key shows on the task as F30's
  `review_fallback`, and `ocr llm test` checks it by hand.
- **"OCR is not ready"** means: `ocr` is not on PATH, is older than F30's minimum, or this
  project, provider and model are not approved (F30's `approvals.json`). Nothing else.
- The reviewer's model is never the executor's: a recipe refuses the same id.
- "GPU sits unused": a server answers, and no task on its routes has run for 10 minutes
  or no run is live.
- "Does the open model pay off?" shows numbers side by side and gives no verdict. Under
  10 finished tasks it says that is too few.

## Contracts

### What each recipe writes at `orch init`

| Key | Simple | Economic | Own |
|---|---|---|---|
| Planner and closer route | none added | `claude/sonnet`, or a packaged standard `codex` route without claude | same |
| Small route | none | `opencode`, the picked OpenRouter model, `tier: cheap`, `task_size: small` | `pi`, the picked `provider/model`, same |
| `verify.reviewer`, `review_model` | not written (decision 5) | `ocr`, a picked model | `ocr`, a picked or typed model |
| `verify.ocr_provider` | — | `openrouter` | the name the person gives |
| `concurrency.per_provider` | — | `opencode: 3` | `pi: 1` |
| `budgets.yaml`, every preset | — | `opencode` 20000000 (decision 1) | `pi` entry removed |
| `vcs.provider`, `dispatch.base_branch`, `vcs.pr_base` | — | `local`, `orch/work`, the branch it started from | same |
| The sample task, if any | — | moved to the small route | same |

With neither claude nor codex installed, Economic and Own are refused: a task handed
over, and a package's closing task, would have nowhere to go. A route key is
`<cli>/<last part of the id>`; taken by a different entry, `<cli>/<vendor>-<name>`; then
the same with `-small`. The work branch is created from the current branch and **not
checked out**. With no commit yet, no branch is made and the recipe says why. The CI
workflow keeps the branch init read, not `orch/work`.

### What `orch recipe add` does to an existing project

"Packaged value" means a value orch's default or one of its templates writes. Each key
prints one line: set, or left and why.

| Key | Replaced when | Otherwise |
|---|---|---|
| Planner and small routes | added when no route does that job; an existing route is never edited | left |
| `verify.reviewer`, `review_model`, `ocr_provider` | written only when `reviewer` is absent or empty | left: "OCR will not run" |
| `verify.enabled`, `verify.review` | never | if false, says OCR will not run |
| `concurrency.per_provider.opencode`, `.pi` | absent, or a packaged value (2 or 3) | left |
| `budgets.yaml` `opencode` (Economic), `pi` (Own), each preset on its own | the entry equals that preset's packaged one: raised to 20000000, or removed | left: "this cap still applies" |
| `vcs.*`, `dispatch.base_branch` | never | prints the lines to set by hand |
| `tasks.json` | never | — |

A project whose sample task already routes `opencode` keeps that route and task as they
are. Its `opencode` budget is still packaged, so Economic raises it, and says that the
old route now shares the higher cap.

### Commands and API

- `orch init --recipe simple|economic|own [--exec <model>] [--review <model>]
  [--ocr-provider <name>] [--work-branch <name>]`.
- `orch recipe models --json`: `{opencode: [...], pi: [{id, context}]}`; a CLI that is
  missing or gives no list is absent, with a line in `errors`.
- `orch recipe add economic|own`, same flags. It prints each key it set and each it left.
- `orch run --small` (only tasks of a small route; dependencies resolve over the whole
  DAG) and `--stop-after <duration>` (no new dispatch after it; running tasks finish;
  `run_ended` `stopped`, detail `stop-after`). `orch estimate --small` too.
- `GET /api/preflight?only_small=` : `[{code, route, detail}]`, codes
  `program_missing`, `model_not_listed`, `review_model_not_listed`, `ocr_not_ready`,
  `base_dirty`. `review_model_not_listed`: `ocr_provider` is `openrouter`, `opencode
  models` answers, and `openrouter/<review_model>` is not in it; for another provider
  orch cannot tell.
- `GET /api/integration`: `{base, pr_base, ahead, files, tasks:[{id,title}], push_cmd,
  pr_cmd, checked_out_dirty}`.
- `GET /api/open-models`: `{servers:[{server, state, routes, running, pending,
  idle_s}], handovers:[{task, from, to, cause, at}]}`; `server` is redacted (F29).

## What does not change

A project that writes no new key behaves as today: `orch init` in batch, `orch run`, the
router, the budgets, the screens. One visible difference: a run prints a line for a
missing program or an unlisted model that would have failed it anyway.

## Out of this phase

The web dashboard gets none of these screens. No recipe for `gemini`, `agy`, `muse` or
`acp` (their routes are still written by hand). No download or install of any model,
server or CLI. No tunnel.

## Rules every task here follows

- Tests first, seen failing (checklist rule 24). No `time.Sleep`, no wall clock.
- Tests use fake CLIs on PATH: no network, no real model, no key in a fixture or output.
- Words on screen in `en`, `es` and `pt`, with an empty state and an error state.
- A new bound method goes through the workspace seam, and an older server answers with a
  coded error, never by ignoring an option. Regenerate bindings as F27 says.
- The main entry stays within `desktop/frontend/scripts/chunk-budget.mjs`: new screens
  load lazily.
- A new command, flag or key gets its row in `docs/CLI.md` or `docs/CONFIG.md`.

**Order.** F31.1.T1, T2, T3 then T4, T5. F31.2.T1, T3 then T2, T4, T5. F31.3 and F31.4
follow. The guide is last.

## F31.1 — Package: recipes

### F31.1.T1 — Apply a recipe to a project

A function that takes a recipe and the picked models and applies the table for a new
project or the one for an existing project. It reports each key set and each left alone.

Done when: these tests pass and were seen failing first —
in `internal/recipe/recipe_test.go`, on real `scaffold.Run` output: after Economic at
init the files hold `local`, `orch/work`, 20000000 and the Claude Sonnet route; after Own
no preset has `pi`; with only codex, the codex route; with neither, refused; Simple writes
nothing; each loads with `router.Load`, `config.Load` and the budget load;
on an existing project, row by row: a packaged value replaced, an edited one left, `vcs.*`
untouched, the project with an `opencode` sample route; Economic then Own keeps both; the
same id for executor and reviewer refused.

Verify: `go test ./internal/recipe ./internal/scaffold ./internal/config ./internal/budget`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Edits YAML that keeps the person's comments.
- **Dependencies**:
- **Files**:
  - `internal/recipe/recipe.go`
  - `internal/recipe/recipe_test.go`
  - `docs/CONFIG.md`

### F31.1.T2 — `orch init --recipe` and `orch recipe`

The flags and both `recipe` commands of *Commands and API*. The wizard asks the recipe,
then the models from the list, numbered, and prints what each recipe needs (which key or
server, and how to check it). For Simple it prints who will review, from the CLIs on
PATH, before the confirmation; with one CLI, "nobody reviews". Economic and Own end with
`orch approve ocr` and what happens until then. An empty list says which command logs in and offers Simple.

Done when: these tests pass and were seen failing first —
in `internal/cli/recipe_test.go`: batch with each recipe; batch with no `--recipe` is
byte-equal to today's output; a model not in the list is refused; the `orch approve ocr` lines; `models --json` with a
missing CLI;
in `internal/scaffold/wizard_test.go`: the questions, Simple by default, the empty list.

Verify: `go test ./internal/cli ./internal/scaffold`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Flags and questions over one function.
- **Dependencies**: F31.1.T1
- **Files**:
  - `internal/cli/recipe.go`
  - `internal/cli/recipe_test.go`
  - `internal/cli/init.go`
  - `internal/scaffold/wizard.go`
  - `internal/scaffold/wizard_test.go`
  - `docs/CLI.md`

### F31.1.T3 — The local work branch

For Economic and Own on a new project: create `orch/work` without checking it out, set the
three keys, and add `vcs.pr_base` (optional; default: origin's default branch).

Done when: these tests pass and were seen failing first, on real temporary repositories —
in `internal/recipe/workbranch_test.go`: the branch exists and HEAD did not move; an
existing `orch/work` is reused and said; no commit: no branch, a warning; a task lands on
it while the folder has uncommitted changes, and they stay.

Verify: `go test ./internal/recipe ./internal/config ./internal/worktree`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One branch and three keys.
- **Dependencies**: F31.1.T1
- **Files**:
  - `internal/recipe/workbranch.go`
  - `internal/recipe/workbranch_test.go`
  - `internal/config/config.go`
  - `docs/CONFIG.md`

### F31.1.T4 — The seam: recipes from the window

Two methods beside `Init`: the model lists, and init with a recipe. Local, daemon, wire
and remote. A server too old for them answers `init.recipe_unsupported`, with words in
`en`, `es` and `pt`.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/initrecipe_test.go`: the argv for each option, a refusal for
a value that starts with `-`;
in `internal/workspace/remote/initrecipe_test.go`: the round trip and the old server;
in `desktop/init_test.go`: a folder that was not added is refused.

Verify: `go test ./internal/workspace/... && cd desktop && CGO_ENABLED=0 go test -tags purego ./...`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A seam change on four sides.
- **Dependencies**: F31.1.T2, F31.1.T3
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/local/init.go`
  - `internal/workspace/local/initrecipe_test.go`
  - `internal/workspace/wire/methods.go`
  - `internal/workspace/daemon/handlers_orch.go`
  - `internal/workspace/remote/orch.go`
  - `internal/workspace/remote/initrecipe_test.go`
  - `desktop/init.go`
  - `desktop/init_test.go`
  - `desktop/frontend/bindings`

### F31.1.T5 — IDE: choose a recipe when setting a project up

The *Initialize* dialog gains the three recipes (Simple selected), one line of what each
needs, pickers filled from the CLI's list (with a search field), the reviewer, and the
list of what will be written. Before *Initialize*, Simple says who will review; after
it, Economic and Own say to approve OCR (F30's approval in the window) and what happens
until then. Loading, no list ("Run `opencode auth login`, then Retry"),
and failure states. An old server shows only today's dialog and says why.

| Key | en | es | pt |
|---|---|---|---|
| `shell.init.recipe.simple` | Simple: Claude or Codex do everything | Simple: Claude o Codex hacen todo | Simples: Claude ou Codex fazem tudo |
| `shell.init.recipe.economic` | Economic: OpenRouter runs the small tasks | Económica: OpenRouter ejecuta las tareas chicas | Econômica: OpenRouter executa as tarefas pequenas |
| `shell.init.recipe.own` | Own: your server runs the small tasks | Propia: tu servidor ejecuta las tareas chicas | Própria: seu servidor executa as tarefas pequenas |
| `shell.init.recipe.reviewed` | Each task is reviewed by another installed CLI, at its default model | Cada tarea la revisa otro CLI instalado, con su modelo por defecto | Cada tarefa é revisada por outro CLI instalado, com o modelo padrão |
| `shell.init.recipe.unreviewed` | With one AI CLI installed, nobody reviews the tasks | Con un solo CLI de IA instalado, nadie revisa las tareas | Com um só CLI de IA instalado, ninguém revisa as tarefas |
| `shell.init.recipe.approve` | Approve OCR. Until then another AI reviews and spends its quota | Aprobá OCR. Hasta entonces revisa otra IA y gasta su cuota | Aprove o OCR. Até lá outra IA revisa e gasta a cota dela |
| `shell.init.recipe.no_models` | No models listed. Log in to the CLI and retry | No hay modelos. Iniciá sesión en el CLI y reintentá | Nenhum modelo. Entre no CLI e tente de novo |
| `shell.init.recipe.title` | Recipe | Receta | Receita |
| `shell.init.recipe.cap` | This raises opencode's cap to 20 million tokens a day. Put a credit limit on the OpenRouter key: orch cannot check that it has one. | Esto sube el tope de opencode a 20 millones de tokens por día. Poné un límite de crédito a la clave de OpenRouter: orch no puede comprobar que lo tenga. | Isso sobe o limite do opencode para 20 milhões de tokens por dia. Coloque um limite de crédito na chave do OpenRouter: o orch não pode verificar se há um. |
| `shell.init.recipe.loading` | Listing the models… | Listando los modelos… | Listando os modelos… |
| `shell.init.recipe.list_failed` | Could not list the models: {error} | No se pudieron listar los modelos: {error} | Não foi possível listar os modelos: {error} |
| `shell.init.recipe.exec` | Model for the small tasks | Modelo para las tareas chicas | Modelo para as tarefas pequenas |
| `shell.init.recipe.review` | Model that reviews | Modelo que revisa | Modelo que revisa |
| `shell.init.recipe.provider` | Provider name in OCR's settings | Nombre del proveedor en la configuración de OCR | Nome do provedor na configuração do OCR |
| `shell.init.recipe.search` | Search | Buscar | Buscar |
| `shell.init.recipe.same` | A model cannot review its own work. Pick another. | Un modelo no puede revisar su propio trabajo. Elegí otro. | Um modelo não pode revisar o próprio trabalho. Escolha outro. |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/recipes.test.ts`: the options sent for each recipe, the same
model refused, each state;
in `src/shell/InitOrch.test.tsx`: Simple by default, both review
sentences, the approval notice, the empty list, the old server.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One dialog with its states.
- **Dependencies**: F31.1.T4
- **Files**:
  - `desktop/frontend/src/recipes.ts`
  - `desktop/frontend/src/recipes.test.ts`
  - `desktop/frontend/src/shell/InitOrch.tsx`
  - `desktop/frontend/src/shell/InitOrch.test.tsx`
  - `desktop/frontend/src/shell/RecipePicker.tsx`
  - `desktop/frontend/src/i18n/parts/shell.ts`
  - `desktop/README.md`

## F31.2 — Package: before a run

### F31.2.T1 — What would stop this run

A pure check over the routes of the tasks the run would dispatch, giving the codes of
*Commands and API*. A model list is asked once per CLI, with the discovery timeout; a list
that cannot be read reports nothing. `orch run` prints one line per problem, with what to
do (for `model_not_listed`: "no key in this environment, or the model is gone"), and goes
on. `GET /api/preflight` serves it. `base_dirty`: the base is checked out somewhere with
uncommitted changes and `vcs.provider` is `local`.

Done when: these tests pass and were seen failing first —
in `internal/preflight/preflight_test.go`: each code, none for a healthy project, a
failing list, a route with no ready task, a `review_model` gone and one that cannot be checked, the
three ways OCR is not ready with no read of OCR's settings, no key value in any detail;
in `internal/dashboard/preflightroutes_test.go`: the answer, and a stakeholder is refused.

Verify: `go test ./internal/preflight ./internal/dashboard ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Existing checks gathered behind one function.
- **Dependencies**:
- **Files**:
  - `internal/preflight/preflight.go`
  - `internal/preflight/preflight_test.go`
  - `internal/dashboard/preflightroutes.go`
  - `internal/dashboard/preflightroutes_test.go`
  - `internal/dashboard/server.go`
  - `internal/cli/run.go`
  - `docs/CLI.md`

### F31.2.T2 — `doctor` checks what a recipe relies on

Two warnings, neither of which changes another check: a server that answers the probe
with no key (F29's probe sends none) and is not a loopback or private address; and a small
`pi` route whose list shows 128K of context ("declare `contextWindow` in `models.json`").

Done when: these tests pass and were seen failing first —
in `internal/doctor/openmodels_test.go`: each warning and its healthy case; the server is
printed redacted.

Verify: `go test ./internal/doctor ./internal/providers`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two small checks.
- **Dependencies**: F31.2.T1
- **Files**:
  - `internal/doctor/openmodels.go`
  - `internal/doctor/openmodels_test.go`
  - `internal/doctor/doctor.go`
  - `internal/providers/pi.go`
  - `docs/CLI.md`

### F31.2.T3 — `--small` and `--stop-after`

As in *Commands and API*.

Done when: these tests pass and were seen failing first —
in `internal/engine/smallonly_test.go`: only small routes start, a dependency on a normal
task holds, a handed-over task is not started by `--small`;
in `internal/engine/stopafter_test.go`, with an injected clock: no new dispatch or retry
after it, running tasks finish, `run_ended` says `stop-after`;
in `internal/cli/estimate_test.go`: `--small`.

Verify: `go test ./internal/engine ./internal/estimate ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One filter and one deadline.
- **Dependencies**: F31.2.T1
- **Files**:
  - `internal/engine/scheduler.go`
  - `internal/engine/runner.go`
  - `internal/engine/smallonly_test.go`
  - `internal/engine/stopafter_test.go`
  - `internal/cli/run.go`
  - `internal/cli/estimate.go`
  - `internal/cli/estimate_test.go`
  - `internal/dashboard/estimateroutes.go`
  - `docs/CLI.md`

### F31.2.T4 — The seam: a run with options

`StartWith(root, {small, stop_after_s})` through local, daemon, wire, remote and the bound
`StartRun`. The trusted-commands check of F27 applies unchanged. A server too old refuses
with `run.options_unsupported`: it never starts a full run instead.

Done when: these tests pass and were seen failing first —
in `internal/workspace/local/runoptions_test.go`: the argv; untrusted commands still ask;
in `internal/workspace/remote/runoptions_test.go`: the old server starts nothing.

Verify: `go test ./internal/workspace/... && cd desktop && CGO_ENABLED=0 go test -tags purego ./...`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A seam change.
- **Dependencies**: F31.2.T3, F31.1.T4
- **Files**:
  - `internal/workspace/workspace.go`
  - `internal/workspace/local/runs.go`
  - `internal/workspace/local/runoptions_test.go`
  - `internal/workspace/wire/methods.go`
  - `internal/workspace/daemon/handlers_runs.go`
  - `internal/workspace/remote/orch.go`
  - `internal/workspace/remote/runoptions_test.go`
  - `desktop/runs.go`
  - `desktop/frontend/bindings`

### F31.2.T5 — IDE: review before starting

*Start run* opens a sheet: tasks, estimated cost and time (with its confidence), quota per
provider, the problems of `/api/preflight`, *Only small tasks*, *Stop after N hours*, and
*Start*. Problems warn and do not block. Nothing ready says so; a failed read says so and
still lets the person start. An older orch with no `/api/preflight` shows the rest.

| Key | en | es | pt |
|---|---|---|---|
| `runfeed.pre.small` | Only small tasks | Solo las tareas chicas | Só as tarefas pequenas |
| `runfeed.pre.stop_after` | Stop starting tasks after (hours) | No empezar tareas después de (horas) | Não iniciar tarefas depois de (horas) |
| `runfeed.pre.model` | {route}: no key in this environment, or the model is gone | {route}: falta la clave en este entorno, o el modelo ya no existe | {route}: falta a chave neste ambiente, ou o modelo não existe mais |
| `runfeed.pre.program` | {route}: the program is not installed | {route}: el programa no está instalado | {route}: o programa não está instalado |
| `runfeed.pre.ocr` | OCR is not installed, too old or not approved (`orch approve ocr`): another AI will review and spend its quota | OCR no está instalado, es viejo o no está aprobado (`orch approve ocr`): revisará otra IA y gastará su cuota | O OCR não está instalado, é antigo ou não foi aprovado (`orch approve ocr`): outra IA vai revisar e gastar a cota |
| `runfeed.pre.review_model` | The review model {model} is no longer listed: another AI may review | El modelo revisor {model} ya no figura: puede revisar otra IA | O modelo revisor {model} não está mais na lista: outra IA pode revisar |
| `runfeed.pre.dirty` | The work branch has uncommitted changes: joining tasks can fail | La rama de trabajo tiene cambios sin commit: la unión puede fallar | O branch de trabalho tem mudanças sem commit: a junção pode falhar |
| `runfeed.pre.error` | Could not check the run: {error} | No se pudo revisar la ejecución: {error} | Não foi possível verificar a execução: {error} |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/nextRun.test.ts`: each problem's words, the options, an old orch;
in `src/shell/RunReview.test.tsx`: start with options, nothing ready, a failed read.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One sheet over three answers.
- **Dependencies**: F31.2.T1, F31.2.T4
- **Files**:
  - `desktop/frontend/src/nextRun.ts`
  - `desktop/frontend/src/nextRun.test.ts`
  - `desktop/frontend/src/shell/RunReview.tsx`
  - `desktop/frontend/src/shell/RunReview.test.tsx`
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`
  - `desktop/README.md`

## F31.3 — Package: the work branch, and what was left

### F31.3.T1 — What the work branch holds

`GET /api/integration`. `push_cmd` and `pr_cmd` are `git push -u origin <base>` and
`gh pr create` (or `glab mr create`, by the remote's host) with the branches quoted. orch
runs neither.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/integrationroutes_test.go`, on a real temporary repository: ahead
and files, the merged tasks, no remote, not a local project (404), a branch name with a
quote.

Verify: `go test ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One read over git and the events.
- **Dependencies**: F31.1.T3, F31.2.T1
- **Files**:
  - `internal/dashboard/integrationroutes.go`
  - `internal/dashboard/integrationroutes_test.go`
  - `internal/dashboard/server.go`

### F31.3.T2 — IDE: the integration view

A section of Quality > Delivery (`Packages.tsx`, loaded lazily) for a local-branch project: work branch against `pr_base`, commits
and files, the tasks in it, the two commands with *Copy*, and the warning when the branch
is checked out with changes. Empty, error and older-orch states.

| Key | en | es | pt |
|---|---|---|---|
| `delivery.work.title` | Work branch {branch} against {base} | Rama de trabajo {branch} contra {base} | Branch de trabalho {branch} contra {base} |
| `delivery.work.empty` | Nothing joined yet | Todavía no se unió nada | Nada foi unido ainda |
| `delivery.work.copy_pr` | Copy the PR command | Copiar el comando del PR | Copiar o comando do PR |
| `delivery.work.error` | Could not read the branch: {error} | No se pudo leer la rama: {error} | Não foi possível ler o branch: {error} |
| `delivery.work.commits` | {count} commits | {count} commits | {count} commits |
| `delivery.work.files` | {count} files | {count} archivos | {count} arquivos |
| `delivery.work.dirty` | The work branch has uncommitted changes: joining tasks can fail | La rama de trabajo tiene cambios sin commit: la unión puede fallar | O branch de trabalho tem mudanças sem commit: a junção pode falhar |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/integration.test.ts`: each state;
in `src/shell/Integration.test.tsx`: copy, the warning, absent for a forge project.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One read-only section.
- **Dependencies**: F31.3.T1
- **Files**:
  - `desktop/frontend/src/integration.ts`
  - `desktop/frontend/src/integration.test.ts`
  - `desktop/frontend/src/shell/Integration.tsx`
  - `desktop/frontend/src/shell/Integration.test.tsx`
  - `desktop/frontend/src/shell/Packages.tsx`
  - `desktop/frontend/src/i18n/parts/integration.ts`
  - `desktop/README.md`

### F31.3.T3 — "While you were away" says what it cost

On the card of F29.8.T6 (`shell/Away.tsx`, `absence.ts`): each project's line adds the cost of the attempts finished while away,
and "not priced" for attempts with tokens and no cost, never 0.

| Key | en | es | pt |
|---|---|---|---|
| `home.away.cost` | Cost: {cost} | Costo: {cost} | Custo: {cost} |
| `home.away.unpriced` | Not priced: {count} attempts | Sin precio: {count} intentos | Sem preço: {count} tentativas |

Done when: these tests pass and were seen failing first —
in `src/shell/Away.test.tsx`: a priced sum, unpriced attempts, neither.

Verify: `cd desktop/frontend && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: Two lines on an existing card.
- **Dependencies**: F29.8.T6
- **Files**:
  - `desktop/frontend/src/shell/Away.tsx`
  - `desktop/frontend/src/shell/Away.test.tsx`
  - `desktop/frontend/src/absence.ts`
  - `desktop/frontend/src/absence.test.tsx`
  - `desktop/frontend/src/i18n/parts/home.ts`

### F31.3.T4 — A small task stays in its files

Decision 2. For an attempt on a small route with a non-empty file list, the local verify
fails when the task's diff has another path, naming them. Allowed: lockfiles of
`package.json`, `go.mod`, `Cargo.toml`, `pyproject.toml`, and new files whose name says
they are tests (`_test.go`, `.test.`, `.spec.`, `test_*.py`). Normal routes are unchanged. Needs `verify.enabled`.

Done when: these tests pass and were seen failing first —
in `internal/verify/scope_test.go`, on a real temporary repository: an outside edit fails,
a lockfile and a new test pass, an edited existing test outside the list fails, a
directory in the list covers its files, a normal route passes.

Verify: `go test ./internal/verify ./internal/engine`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One comparison in the gate.
- **Dependencies**: F31.1.T3
- **Files**:
  - `internal/verify/scope.go`
  - `internal/verify/scope_test.go`
  - `internal/verify/verify.go`
  - `internal/contract/contract.go`
  - `internal/engine/verifygate.go`
  - `docs/CONFIG.md`

## F31.4 — Package: open models in the IDE

### F31.4.T1 — The state of the open models

`GET /api/open-models`. Each server of a route is probed on request (F29's probe, off the
request's lock, 5 s). `idle_s` is the time since a task on its routes last ran.
`handovers` are the `escalate` events with a `cause`, newest 50.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/openmodelsroutes_test.go`: up, down and no probe; idle, busy and
never used; hand-overs; no server: empty lists; the address redacted; a stakeholder is
refused.

Verify: `go test ./internal/dashboard ./internal/providers`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: A read over events and a probe.
- **Dependencies**: F31.3.T1
- **Files**:
  - `internal/dashboard/openmodelsroutes.go`
  - `internal/dashboard/openmodelsroutes_test.go`
  - `internal/dashboard/server.go`

### F31.4.T2 — IDE: the open-models panel

A lazy section of Delivery, shown when a project has a small route: each server's state,
running and waiting small tasks, the hand-overs with their cause, and the idle warning.
*Refresh*; it also refreshes every 30 s while shown.

| Key | en | es | pt |
|---|---|---|---|
| `delivery.open.title` | Open models | Modelos abiertos | Modelos abertos |
| `delivery.open.up` | Server answering | El servidor responde | O servidor responde |
| `delivery.open.down` | Server down | Servidor caído | Servidor fora do ar |
| `delivery.open.idle` | The server has been unused for {time}. If you pay by the hour, turn it off | El servidor está sin uso hace {time}. Si pagás por hora, apagalo | O servidor está sem uso há {time}. Se você paga por hora, desligue |
| `delivery.open.handed` | {task} went from {from} to {to}: {cause} | {task} pasó de {from} a {to}: {cause} | {task} passou de {from} para {to}: {cause} |
| `delivery.open.empty` | No task has been handed over | Ninguna tarea pasó a otro modelo | Nenhuma tarefa passou para outro modelo |
| `delivery.open.error` | Could not read the models: {error} | No se pudieron leer los modelos: {error} | Não foi possível ler os modelos: {error} |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/openModels.test.ts`: each state, each cause's words;
in `src/shell/OpenModels.test.tsx`: the warning, the old orch, no refresh when hidden
(injected scheduler).

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: One panel.
- **Dependencies**: F31.4.T1, F31.3.T2
- **Files**:
  - `desktop/frontend/src/openModels.ts`
  - `desktop/frontend/src/openModels.test.ts`
  - `desktop/frontend/src/shell/OpenModels.tsx`
  - `desktop/frontend/src/shell/OpenModels.test.tsx`
  - `desktop/frontend/src/shell/Delivery.tsx`
  - `desktop/frontend/src/i18n/parts/delivery.ts`
  - `desktop/README.md`

### F31.4.T3 — Metrics that answer whether it pays

Per route, new fields and no change to old ones: `handed_over` (its tasks that also ran
on another route), `cost_per_finished_usd` (every attempt of every task of the route,
finished or not, over the finished ones), `agent_s_per_finished`, `unpriced_attempts`.
`orch metrics` prints them.

Done when: these tests pass and were seen failing first —
in `internal/project/metrics_test.go`: a hand-over, a blocked task's cost counted, no
finished task, unpriced attempts.

Verify: `go test ./internal/project ./internal/cli ./internal/dashboard`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Four figures from rows already read.
- **Dependencies**:
- **Files**:
  - `internal/project/metrics.go`
  - `internal/project/metrics_test.go`
  - `internal/cli/metrics.go`
  - `docs/CLI.md`

### F31.4.T4 — IDE: does the open model pay off

In the panel, one table of the routes: finished tasks, first-attempt success, handed over,
cost and agent time per finished task. A route with unpriced attempts shows "no price"
beside the cost. Under 10 finished tasks: "Too few tasks to compare". No tasks and older
orch states.

| Key | en | es | pt |
|---|---|---|---|
| `delivery.pays.title` | Does the open model pay off? | ¿Conviene el modelo abierto? | O modelo aberto compensa? |
| `delivery.pays.few` | Too few tasks to compare | Muy pocas tareas para comparar | Poucas tarefas para comparar |
| `delivery.pays.no_price` | no price | sin precio | sem preço |

Done when: these tests pass and were seen failing first —
in `desktop/frontend/src/openModels.test.ts`: the rows, few tasks, no price, old orch.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One table.
- **Dependencies**: F31.4.T2, F31.4.T3
- **Files**:
  - `desktop/frontend/src/openModels.ts`
  - `desktop/frontend/src/openModels.test.ts`
  - `desktop/frontend/src/shell/OpenModels.tsx`
  - `desktop/frontend/src/delivery.ts`
  - `desktop/frontend/src/i18n/parts/delivery.ts`

Notes from F31.4.T3, as built (commit 2229525a):

- A row's key is `backend/model`, not the router key. All cost and agent time of a task is
  on the route of its first attempt, so a route that only receives hand-overs has attempts,
  0 tasks and no cost per finished task. The table must expect such rows.
- Attempts that ended on a model server's failure (`server_down`) are left out of every
  figure, their time and cost too.
- `unpriced_attempts` > 0 means the cost is incomplete or partly at the default price: show
  "no price" beside it. `estimated_per_finished_usd` is the part of `cost_per_finished_usd`
  that pricing.yaml priced.
- A route can show `handed_over` with 0 tasks and 0 attempts (handed over before any counted
  attempt, or a key the router no longer has).
- Show cost from the F31 fields, not from `cost_per_done_usd`, which adds recorded cost only.

## F31.5 — Package: the guide

### F31.5.T1 — The guide, in English

`docs/OPEN-MODELS.en.md`, for a person who has never used orch:

1. What each recipe is, what it costs and what leaves the machine (OCR and the executor
   send code to the provider).
2. Simple, Economic (an OpenRouter key **with a credit limit**, `opencode auth login`),
   Own (a server with a key, `models.json` with `apiKey` as `$NAME` or `!command` and
   `contextWindow`), and both together. Economic and Own include `orch approve ocr`, what
   happens without it, and `ocr llm test`.
3. How to check each step, with the command and what it prints when it is right.
4. The work branch and the final PR. Hooks: one that runs at `run_ended` to stop a paid
   machine, and why the machine also needs its own idle stop.
5. Suggested models **with the date they were read**, and how to choose again.
6. A table **Tried / Not tried**. Not tried unless the *Manual check* says otherwise: a
   real model through pi, an L4 on Colab, OCR with a local model.
7. Colab, as decision 3: not tried; Colab's FAQ lists "connecting to remote proxies" among
   what it disallows, so exposing a model from it is at least a grey area; link the FAQ.

Every fact about another program cites its documentation or a capture of this repository.
State no rule of Colab's that its FAQ does not state.

Done when: this test passes and was seen failing first —
in `internal/cli/guide_test.go`, over `docs/OPEN-MODELS.en.md`: every `orch` line of a
code block names a command and flags that exist in the command tree (as
`skills_contract_test.go` does for skills); `findings.Redact` changes nothing in the file;
`orch approve ocr` and every recipe name appear. Commands of other programs are not
checked by it: each cites its documentation.

Verify: `go test ./internal/cli -run Guide`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: Writing from the built behaviour.
- **Dependencies**: F31.1.T2, F31.2.T3, F31.3.T1, F31.4.T4
- **Files**:
  - `docs/OPEN-MODELS.en.md`
  - `internal/cli/guide_test.go`

### F31.5.T2 — The guide in Spanish and Portuguese

The same sections and commands. Link the three from the manuals and `docs/README.md`.
Code blocks hold no prose, so they are the same in the three.

Done when: these tests pass and were seen failing first —
in `internal/cli/guide_test.go`: the checks of F31.5.T1 over the three files; the code
blocks of `es` and `pt` are byte-equal to those of `en`, in order; the headings have the
same levels; the manuals and `docs/README.md` link the three.

Verify: `go test ./internal/cli -run Guide`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Translation.
- **Dependencies**: F31.5.T1
- **Files**:
  - `docs/OPEN-MODELS.es.md`
  - `docs/OPEN-MODELS.pt.md`
  - `internal/cli/guide_test.go`
  - `docs/README.md`
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`

## Manual check

For the maintainer, on a Mac, with a packaged build. Agents do not open the app. Steps 2
to 4 spend money.

1. `orch init` in batch with no recipe: the files are as before.
2. Create a project in the IDE with each recipe. Economic: run `orch approve ocr`; a small
   task runs, is reviewed by OCR,
   lands on `orch/work`; your folder did not change. Copy the PR command.
3. Economic, app opened from Finder, key only in `.zshrc`: the sheet says so before start.
4. Own with a real server: a task runs; stop the server, the panel says it is down; start
   it and wait 10 minutes with no task: the idle warning. This is the real-model test
   nobody has done; write the result in the guide's table.
5. Follow the guide on a clean account, in Spanish, without asking anyone.
