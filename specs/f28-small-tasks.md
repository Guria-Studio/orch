---
type: spec
project_id: orch
phase: 28
version: 0.1
depends_on:
  - docs/CONFIG.md
  - docs/CLI.md
  - docs/SPEC-FORMAT.md
  - desktop/README.md
  - specs/f27-fresh-files-trusted-runs.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Small tasks for open-weight models
---

# F28 — Small tasks for open-weight models

A capable model (Claude Sonnet, or the equivalent Codex model) plans, and an
open-weight model only executes. For that the planner has to know which routes
take small tasks, orch has to say when a task is too big for its route, and the
agent has to get little else than its task. Six gaps, all confirmed in the code
of `develop` at f52a7959:

1. **A route cannot say what size of task it takes.** `RouteEntry`
   (`internal/model/route.go`) has a price tier and no size. A tier is not a
   size: a cheap model can be able, and an expensive one can be slow.
2. **The planner has one size for everybody.** The `orch-spec` skill says 1–4 h
   for every task and picks the model by `tier`.
3. **Nothing says that a task is too big, or has no estimate.** `orch validate`
   checks ids, dependencies, cycles, routes and specs. A task with estimate 0
   runs with the default time limit and nobody is told.
4. **The agent is sent to a whole file.** The prompt (`internal/prompt`) gives a
   path with an anchor and says READ FIRST. The agent opens the file, and the
   specs of this repository go up to 76 KB. The code blocks of the task are only
   there, because the parser drops them from the description.
5. **Every dispatch loads the person's skills.** No adapter in
   `internal/providers` turns them off. With 82 skills, pi's first request was
   measured at 52,862 characters, and 2,408 without them.
6. **`orch atomize` drops what it cannot read and says nothing.** A field written
   `- **Model:** value` or `- Model: value`, a path without backticks, an
   estimate such as `~2h`: the task is created with no model, no files or 0 h.
   On a task that already exists, `--apply` then blanks its model.

Decisions (agreed with the owner, or the simplest option that fits what was
agreed; a task does not reopen them):

- **D1. The size is a field of the route**, `task_size: small`, and it is the
  only signal. Not `tier`, not the name of the model, not whether its weights are
  open. A route without it takes normal tasks.
- **D2. Advice never changes an exit code.** It is not an error and not one of
  today's warnings: it has its own list.
- **D3. The size of an attempt is that of the route that runs it.** When a
  failover or an escalation moves a task to another route, the prompt and the
  skills follow the new route.
- **D4. A small task gets its section of the spec in the prompt**, as written,
  while it fits.
- **D5. A small route launches its CLI with skills off, where the CLI can.**
  Where it cannot, orch says so and runs the task. Which skills is decision 2.
- **D6. `orch atomize` reports what it did not read. It does not guess.** What it
  reads, and the tasks it writes, stay the same.

**What does not change for a route without `task_size`.** No packaged route and
no template gets the field, so every existing project is in this case:

- the prompt, byte for byte: the goldens in `internal/prompt/testdata/` do not
  move;
- the arguments and the environment of every CLI;
- `tasks.json`, and what `orch atomize` reads from a spec;
- `orch validate`: its `errors`, `summary` and `exit_code`. The one visible
  difference is the agreed one: a task with no estimate is named in the new list;
- the window: no new mark, except on a task with no estimate;
- an older orch, which ignores a field of a route that it does not know. The same
  `model_router.yaml` works with both.

Out of this phase: escalating, pausing or cutting a stuck agent and retry budgets
(stage 2); reviews (3); recipes (4); counting tokens in `orch validate`; turning
advice into errors; `pi` as a target of `orch install-skills`.

## Decisions for the owner

The spec is written with the recommended answer of each one.

1. **Does advice leave `orch validate` at exit 0?** Any warning gives exit 1
   today, and every task that `orch sync issues` creates has estimate 0.
   Recommended: yes, exit 0. Otherwise scripts that pass today would fail.
2. **Does a small route turn off every skill, or only the person's?** Agreed was
   "the person's skills off"; the project's own were not discussed. `pi`, `codex`,
   `opencode` and `claude` can do either.

   - **(a) Every skill off.** One fixed argument or rule per CLI. It costs the
     project's skills: of the project, a small task sees only its `CLAUDE.md` or
     `AGENTS.md`. On claude it also takes the `Workflow` tool, whose text grows
     when skills are off (97,788 characters if it stays).
   - **(b) Only the person's off.** The project's skills stay. orch has to read
     skill folders at each launch, in a different way for each CLI:

   | CLI | How (b) is done | Today | (b) | (a) |
   |---|---|---|---|---|
   | `pi` | `--no-skills`, and `--skill` for each skill folder of the project | 67,059 | 6,370 | 5,801 |
   | `opencode` | deny every skill, then allow each one of the project by its id | 21,643 | 20,356 | 18,951 |
   | `codex` | the bundled ones off, and each `SKILL.md` of the person off by its path | 55,220 | 54,657 | 53,993 |
   | `claude` | each skill of the person off by its name, in `skillOverrides` of `--settings` | 90,198 | 88,651 | 74,246 |

   Characters of the first request, measured; compare inside a row only. `pi` and
   `claude` had 82 personal skills and one of the project, `opencode` three and
   three, `codex` two and one. Two limits of (b): on `pi` it loads skills that a
   dispatch does not load today, because pi leaves out those of a folder nobody
   trusted; on `claude` it does not reach the skills of plugins. claude's short
   form, `--setting-sources project,local`, is not an option: it also drops the
   person's permission rules (in the test, a command they deny ran), environment,
   hooks, plugins, agents and MCP servers.

   Recommended: (a), although it goes further than what was agreed. What a small
   task needs is written in the task, and a fixed argument cannot miss a folder. A
   task that needs a skill of the project goes on a route without `task_size`. With
   (b), F28.3.T2 is written again and `skills_off` gets one more value.
3. **`gemini`, `agy` and `acp` cannot turn skills off, and `muse` only some.** May
   a small route use them? Recommended: yes, with a visible note in the window and
   in the docs, not a refusal.
4. **The section goes inside the prompt, up to 8,000 characters.** The other
   option is a path plus "read only this heading", which costs nothing but trusts
   the model to stop reading. Recommended: inside, and the path for a longer one.
5. **"Review before starting" is, in this phase, the count of small tasks and of
   tasks with advice next to *Start run*.** Cost, quota and keys arrive with the
   stages that compute them. Recommended: yes.

## Contracts

**The route** (F28.1.T1 writes it). In `internal/model/route.go`:

    const TaskSizeSmall = "small"
    TaskSize *string `yaml:"task_size,omitempty"`     // field of RouteEntry; nil is the normal size
    func (e RouteEntry) SmallTasks() bool

and in `internal/router/router.go`, `func (r Router) SmallTasks(key string) bool`,
false for a key with no route.

**Advice** (F28.2.T1 writes it). In a new `internal/graph/advice.go`:

    const SmallMaxFiles, SmallMaxHours = 3, 1
    type Advice struct { TaskID, Kind string; Value, Limit float64 }
    func Advise(tasks []model.Task, small func(model string) bool) []Advice
    func (a Advice) Problem() Problem                 // Severity "advice"

| Kind | When | Value | Limit |
|---|---|---|---|
| `size.files` | small route, more than 3 files | files named | 3 |
| `size.estimate` | small route, estimate over 1 h | hours | 1 |
| `estimate.missing` | any route, estimate 0 or less | 0 | 0 |

The order is that of the tasks, then that of this table. A task whose status is
`done` gets none, and neither does a task with no id, which is already an error.

**What a CLI can turn off** (F28.3.T2 writes it), `providers.SkillsOff(b
model.Backend) string`. Checked against each CLI's own documentation, and measured
where the last column says so: the CLI ran against a local fake server with marker
skills in a temporary home, and the request it sent was read.

| Backend | Answer | What a small route adds | Checked on |
|---|---|---|---|
| `pi` | `all` | `--no-skills` | 1.7.0, measured |
| `codex` | `all` | `-c skills.include_instructions=false` | 0.180.0, measured |
| `opencode` | `all` | a last rule in `permissions` of `OPENCODE_CONFIG_CONTENT` that denies `skill` | 2.5.1, measured |
| `claude` | `all` | `--disable-slash-commands --disallowedTools Workflow` | 2.1.358, measured |
| `muse` | `partial` | `--no-foreign-personal-context`: the skills and personal rules it takes from other CLIs. Its own and its built-in skills stay | 1.5.5, `--help` only |
| `gemini` | `none` | nothing: only its settings files turn skills off | 0.72.0, documentation |
| `agy` | `none` | nothing: no documented option | 1.6.4, documentation |
| `acp` | `none` | nothing: it depends on the agent behind the bridge | code |

`all` covers the person's skills, the project's and those the CLI brings: option (a)
of decision 2. MCP servers, `CLAUDE.md` and `AGENTS.md` stay, and on claude so do the
person's permission rules, environment and hooks (measured). The files stay on disk,
where an agent could still open one by its path.

**What the window reads** (F28.5.T1 writes it). New optional fields, absent when
there is nothing to say and absent from an older orch:

    task (/api/tasks, /api/task/{id}):  task_size?: "small"
                                         advice?: { kind: string; value: number; limit: number }[]
    route (/api/router):                 task_size?: "small"
                                         skills_off?: "all" | "partial" | "none"   // small routes only

Rules every task here follows:

- **A route without `task_size` behaves as before.** Each task has a test for it.
- **Tests first** (review checklist rule 24): written and seen failing before the
  code, and the PR says so. No `time.Sleep` and no wall clock in an assertion.
- **Verify, then finish.** Each task ends with a `Verify` line. When it passes and
  the listed tests exist, the task is done: no further tests, no extra changes.
- **Words.** Every new text a person reads in the window exists in en, es and pt in
  `desktop/frontend/src/i18n/parts/`.
- **Budget.** A task marked *main entry* also runs, in `desktop/frontend`, `pnpm
  build && node scripts/chunk-budget.mjs`, and states the delta in its PR.
- **No new dependency**, and **never open the app**: that is the maintainer's
  *Manual check* at the end of this file.

No browser E2E package (a Wails window, as in F1–F27).

Order: F28.1.T1 first. Then F28.2.T1, F28.3.T1 and F28.3.T2 can run at the same
time. F28.4.T1 waits for F28.2.T1 only because both edit `docs/CLI.md`. F28.4.T2
closes the planner's side. In the window, F28.5.T1 comes first, F28.5.T2 and
F28.5.T3 can run together, and F28.5.T4 is last. F28.6.T1 can start when the
commands exist.

## F28.1 — Package: the size of a route

### F28.1.T1 — A route can say `task_size: small`

Add `TaskSize`, `TaskSizeSmall` and both `SmallTasks` methods as the *Contracts*
section writes them. Imitate `ServiceTier` in the same two files: a pointer, a doc
comment, and a check in `validateEntry`.

The only value is `small`. Anything else is a `*FormatError` that names the entry
and says what to write:

    entry 'pi/qwen' field `task_size` must be 'small' (leave it out for the normal size), got 'big'

An empty `task_size:` is the same as no field. `SetRoute` keeps the field of the
route it changes; `AddMissing` and `InferEntry` never write one: only a person
knows what a model can handle.

Document it in the header of `internal/scaffold/defaults/model_router.yaml`, as a
comment and on no route, and add the reason to that file's entry in
`defaultsDivergedFromPython` (`internal/scaffold/scaffold_test.go`). In
`docs/CONFIG.md`, section *`model_router.yaml` — the routes*, add it to the list of
fields and write a short part *`task_size`* with an example of a `pi` route: what it
means, that it is not `tier`, that a route without it is unchanged, and that a
failover or an escalation follows the size of the route it lands on.

Done when: these tests pass and were seen failing first —
in `internal/router/router_test.go`: a route with `task_size: small` loads and
`SmallTasks` is true for its key; a route without it, one with an empty value and an
unknown key are false; `task_size: big` and `task_size: ""` are errors that name the
entry and the value; `SetRoute` on a small route keeps the field; `AddMissing`
writes none; the packaged router has no small route;
and `TestPackagedDefaultsMatchPython` and the packaged golden of
`internal/router/testdata/` pass, the golden unchanged.

Verify: `go test ./internal/model/... ./internal/router/... ./internal/scaffold/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 1.5h
- **Reason**: One optional field with a close example to imitate; everything else in the phase reads it.
- **Dependencies**:
- **Files**:
  - `internal/model/route.go`
  - `internal/router/router.go`
  - `internal/router/router_test.go`
  - `internal/scaffold/defaults/model_router.yaml`
  - `internal/scaffold/scaffold_test.go`
  - `docs/CONFIG.md`

## F28.2 — Package: advice in validate

### F28.2.T1 — `orch validate` advises on size and on a missing estimate

Write `internal/graph/advice.go` as the *Contracts* section says. It is pure, like
the rest of the package. `Problem()` gives these texts; the numbers come from the
constants:

    size.files        field files          names 5 files; a task for a small route names up to 3
    size.estimate     field estimateHours  is estimated at 2h; a task for a small route takes up to 1h
    estimate.missing  field estimateHours  has no estimate; its agent gets the default time limit

The remediation of the first two says to split the task in its spec, and that of
`size.files` adds `orch task edit --id <ID> --files a,b` for a task already in
`tasks.json`, because `orch atomize` keeps the files of an existing task. The third
names the spec's estimate field and `orch task edit --id <ID> --estimate 1`.

In `internal/cli/validate.go` call `Advise` on the loaded tasks, with
`rtr.SmallTasks` when the router loaded and a function that answers false when it did
not. Keep the advice out of `problems`: `buildValidatePayload` counts everything that
is not an error as a warning, and that gives exit 1. The payload gets one new key,
last and with `omitempty`: `advice`, a list of `graph.Problem`. In the human report,
when there is any, print it after today's lines and table, with the columns KIND,
TASK, FIELD and MESSAGE under this line:

    2 advice (exit code unchanged)

Do not add advice to `graph.Validate`: `orch doctor`, `internal/project/taskedit.go`
and `internal/sitegen` read it too.

Docs in the same PR: the `validate` row of `docs/CLI.md`, and in `docs/PREFLIGHT.md`
the list of checks and the exit codes.

Done when: these tests pass and were seen failing first —
in `internal/graph/advice_test.go`: on a small route 3 files and 1 h give nothing,
4 files give `size.files` with value 4 and limit 3, 1.5 h gives `size.estimate`, and
a task can have both; the same tasks on a normal route give nothing; estimate 0
gives only `estimate.missing`, on both kinds of route; a `done` task and a task with
no id give nothing; the order is that of the tasks;
in `internal/cli/testdata/script/validate.txtar`: a project whose only finding is
advice exits 0, prints the line above, and its JSON has `"errors":[]`,
`"warnings":0`, `"exit_code":0` and an `advice` list; a project with nothing to say
has no `advice` key; a missing router still exits 2; and every case already in that
file passes unchanged.

Verify: `go test ./internal/graph/... ./internal/cli/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: A pure check, plus an output that scripts already read and that must not move.
- **Dependencies**: F28.1.T1
- **Files**:
  - `internal/graph/advice.go`
  - `internal/graph/advice_test.go`
  - `internal/graph/problem.go`
  - `internal/cli/validate.go`
  - `internal/cli/testdata/script/validate.txtar`
  - `docs/CLI.md`
  - `docs/PREFLIGHT.md`

## F28.3 — Package: a small dispatch

### F28.3.T1 — The prompt of a small task carries its own section of the spec

`prompt.Options` gets `Small bool` and `Section string`. With `Small` false nothing
is read from `Section` and the prompt is today's, byte for byte.

**Who fills them.** `spawnOne` in `internal/engine/scheduler.go`, where it builds the
options: `Small` is `route.SmallTasks()`, with the route of this attempt (D3).
`Section` is `project.SpecSection(workdir, SpecRoot, task.SpecRef)`, only when
`Small` is true, `specState` is `prompt.SpecUnchecked`, the ref has an anchor
and its file is inside the project: without an anchor `SpecSection` returns the
whole file. A read error is logged and leaves
it empty.

**What `Render` does with `Small`.**

- *The section fits.* The `<description>` block carries the section as written, its
  heading, fields and code blocks included: it is what the agent would have read by
  opening the file. If a line of the task's description is not in the section
  (someone edited the task after `orch atomize`; compare lines trimmed, blank ones
  left out), the description goes first, then a line `From the spec:`, then the
  section. It fits when all of it is at most `descriptionMax` characters. The spec
  line and step 1 become:

      Spec ref: specs/f1-auth.md#F1.1.T1 (its section is the description above, whole: do not open the file)
      1. The description above has the exact acceptance criteria for F1.1.T1.

- *It does not fit.* The description is today's, a warning for the operator says how
  long the section is, and the two lines become:

      Spec ref (READ FIRST): specs/f1-auth.md#F1.1.T1 (read only the section under that heading, not the rest of the file)
      1. Read that section, and only it, for the exact acceptance criteria for F1.1.T1.

- *No section* (no spec ref, no anchor, or a missing file or heading): today's text.

When the whole prompt is over `promptMax`, drop the lessons and the dependency notes
as today; if it is still over and the section is inside, use the second form before
cutting any description.

The section goes through `fence`, as the description does. Update the package
comment that says specs are never inlined. The code of the reviewer's prompt
(`internal/verify`) is not touched, but it reads the same `SpecSection`, so its
section of the spec changes with it: a task's section now keeps the subheadings of
the task's own level (`### Contract`), and higher ones that come before its fields,
and a `#` line inside a `~~~` or longer fence no longer cuts it.

Done when: these tests pass and were seen failing first —
in `internal/prompt/small_test.go`: a section that fits is inside the block with its
code block, and both lines are the ones above; a description edited after the spec is
kept in front of it; a section over the limit gives the second form and a warning;
no section gives the same bytes as `Small` false; a prompt over `promptMax` falls back
to the second form with its description whole; a `</description>` inside the section
cannot close the block;
in `internal/engine/small_prompt_test.go`: for a spec with two tasks, the prompt file
of a small route has the task's section and none of its neighbour's text; the same
task on a normal route has today's prompt; after a failover from a small route to a
normal one, the second prompt is today's;
and every golden in `internal/prompt/testdata/` passes unchanged.

Verify: `go test ./internal/prompt/... ./internal/engine/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The text is contract with the agent and frozen by goldens; the forms and the order of the cuts are fixed here.
- **Dependencies**: F28.1.T1
- **Files**:
  - `internal/prompt/prompt.go`
  - `internal/prompt/small_test.go`
  - `internal/engine/scheduler.go`
  - `internal/engine/small_prompt_test.go`

### F28.3.T2 — A small route launches its CLI with skills off

Every skill, the project's included (option (a) of decision 2).

Add `internal/providers/skills.go` with `SkillsOff` and its three answers (`all`,
`partial`, `none`), and make each adapter do what the table of the *Contracts*
section says when `req.Route.SmallTasks()`. `Request` already carries the whole route,
so it needs no new field. When it is false, `Argv` and `Env` do not change.

- pi, codex, claude and muse: the arguments of the table, after the ones the adapter
  adds today.
- opencode: `opencodeEnv` appends
  `{"action":"skill","resource":"*","effect":"deny"}` to the `permissions` list of the
  config, and creates the list when there is none. The last rule that matches wins, so
  it goes at the end; it also wins over an old `permission.skill` key (measured).
  Everything else the operator's value holds stays. A `permissions` that is not a list
  is an error, as `mcp` is today. `OpencodeEnvWithoutOrchMCP`, for `orch ci review`,
  does not add it.
- gemini, agy and acp: nothing, and a comment in each that says why.

On claude, do not use `--setting-sources`: it leaves out the person's skills and also
their permission rules, so a command they deny would run.

Do not look for another way in those three, such as editing a settings file of the
person or a temporary home: orch does not change the person's configuration, and
their login lives there.

Put the table in `docs/CONFIG.md`, after the part on `task_size`, with these facts: the
project's own skills are off too, and a task that needs one goes on a route without
`task_size`; what stays on (MCP servers, `CLAUDE.md`, `AGENTS.md`); and the CLI versions
it was checked on.

Done when: these tests pass and were seen failing first —
in `internal/providers/skills_test.go`: for every backend of `model.Backends`, a small
route changes the arguments or the environment exactly when `SkillsOff` is not `none`,
and a normal route changes neither; the exact arguments of pi, codex, claude and muse;
the opencode config gets the rule last, after the operator's own rules, with `mcp` and
the other keys kept; a `permissions` that is not a list is an error that names the
variable; `OpencodeEnvWithoutOrchMCP` has no rule for skills;
and `TestPiArgv`, `TestCodexArgv`, `TestOpencodeArgv` and
`TestOpencodeEnvKeepsTheOperatorsConfig` pass unchanged.

Verify: `go test ./internal/providers/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One documented switch per CLI, listed here; the care is in the merge of opencode's config.
- **Dependencies**: F28.1.T1
- **Files**:
  - `internal/providers/skills.go`
  - `internal/providers/skills_test.go`
  - `internal/providers/pi.go`
  - `internal/providers/codex.go`
  - `internal/providers/opencode.go`
  - `internal/providers/claude.go`
  - `internal/providers/muse.go`
  - `internal/providers/gemini.go`
  - `internal/providers/agy.go`
  - `internal/providers/acp.go`
  - `docs/CONFIG.md`

## F28.4 — Package: writing the tasks

### F28.4.T1 — `orch atomize` says what it did not read in a task

F27.4.T1 made the parser report a header it cannot read. Do the same for what is
inside a task (`internal/atomize/parse.go`). Only warnings are new: the parsed tasks
stay identical, and the exit code too.

Report these, outside code fences and HTML comments:

1. **A line that looks like a field and is not one.** The label is one the parser
   knows, in English or Spanish, and the line is bold with the colon inside
   (`**Model:** x`), bold with no colon (`**Estimate** 2h`), bold without the bullet,
   or a plain bullet with a colon (`- Model: x`). A sentence that starts with one of
   those words is not reported: it needs the bold, or the bullet and the colon.
2. **A field given twice in one task.** The second one replaces the first. It usually
   means that a header between them was not read, a `####` one for example, so two
   tasks became one.
3. **A path that was not taken**: a bullet under the files field that is not exactly
   one path in backticks (`src/a.go`, or a path followed by a note), and a files field
   with text and no backticks. The first such bullet ends the list, so name each path
   lost after it.
4. **An estimate with no number at its start**, such as `~2h`. An empty one is not
   reported: `orch validate` advises on it.
5. **A line that is only a task title in bold**, an id with a separator and a title.

One warning per task, because the diff shows ten in all: the file and the line of the
first problem, the task, each problem with its line, and the correct form. In Spanish,
as the other warnings of the parser:

    specs/f1.md:18: task F1.1.T2: no se leyó: línea 18 (campo Model), línea 19 (campo Estimate), línea 22 (archivo src/a.go). Forma correcta: '- **Model**: valor'; los archivos, uno por línea entre backticks

Lines are those of the file, with frontmatter and CRLF counted, as the header
warnings do. The patterns above were tried on every Markdown file of this repository
(255 tasks) and matched nothing, so no existing spec gets a new warning.

Update `docs/SPEC-FORMAT.md` (Spanish: the golden rule at the top names what is
reported, and the *Limitaciones* section) and the `atomize` row of `docs/CLI.md`. The
skill is F28.4.T2's.

Done when: these tests pass and were seen failing first —
in `internal/atomize/dropped_test.go`: each form of the five points gives one warning
with the right line, also with frontmatter and with CRLF; three problems in one task
give one warning that names the three lines; the paths after the first unread bullet
are named; the parsed task is the same as before the change; the same text in a code
fence or an HTML comment gives none; a sentence that begins with "Files under" and a
bold label the parser does not know give none of these; every spec under the
repository's `specs/`, and what `orch import` writes, give none;
and the goldens under `internal/atomize/testdata/` pass unchanged.

Verify: `go test ./internal/atomize/... ./internal/cli/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Line patterns with many cases around a parser that must keep reading the same; the cases are listed.
- **Dependencies**: F28.2.T1
- **Files**:
  - `internal/atomize/parse.go`
  - `internal/atomize/dropped_test.go`
  - `docs/SPEC-FORMAT.md`
  - `docs/CLI.md`

### F28.4.T2 — The planner sizes a task from its route

Rewrite the *Rules for good tasks* of `internal/skills/orch-spec/SKILL.md` in two
layers, and put the order of decision before them. Keep the rules on slices,
skeletons, shared files and ids as they are. The numbers are a starting point, and the
skill says so.

**Order of decision**, in these words or shorter ones:

1. Separate the work by behaviour, and look at how hard each part is.
2. Give design, integration and security, and the files that join the slice (shared
   types, router, registry, entry point), to a Claude or Codex route without
   `task_size`. Filling a stub in a file the skeleton left does not make that file
   shared.
3. Give the mechanical, well-defined work to a route with `task_size: small`, when
   `.orchestrator/model_router.yaml` has one. If it cannot be cut into pieces that each
   pass their own `Verify` within a small task's limits, give it whole to a route
   without `task_size`.
4. Size each task by its route: a small route takes small tasks, a route without the
   field takes normal ones. Never guess from the model's name, its price, its `tier`
   or whether its weights are open.
5. `orch-tasks` applies the spec and runs `orch validate`: split here each task it
   calls too big.

**The two layers:**

| | Every task | Small route | Any other route |
|---|---|---|---|
| Verification | one `Verify:` command in the description; with nothing to test, say so | the same | the same |
| End | when it passes, finish: no more tests | the same | the same |
| Signatures, paths, an example to imitate | present | complete | only what it cannot find itself |
| Of the spec, what the agent reads | its section first | only its section | more if it needs it |
| Files to write | exact paths | up to 3, tests included | no new limit |
| Reading in all | — | about 15,000 tokens | no new limit |
| Estimate | never empty | 0.5–1 h | 1–4 h, never above 8 h |

Say why normal tasks do not shrink: each one pays for its own start, reading, check
and merge. Say what a small section must hold, since the agent gets it and nothing else
of the spec: keep it under 8,000 characters (a longer one is not put in the prompt), with
no "as above" and no rule that is only in the text of the phase; repeat it in the task.

Add one small task as an example, in a fence of its own after the first one:

```markdown
# F3 — Prices

## F3.1 — Package: format

### F3.1.T1 — Format a price in cents

In `src/format/price.ts` export `formatPrice(cents: number, currency: string): string`.
Imitate `formatDate` in `src/format/date.ts`: same `Intl` use, same default locale.

Done when: these tests pass in `src/format/price.test.ts` — 1999 and "USD" give
"$19.99"; 0 gives "$0.00"; a negative amount keeps its sign.

Verify: `pnpm vitest run src/format/price.test.ts`. When it passes, finish; add no
more tests.

- **Model**: pi/local-small
- **Estimate**: 0.5h
- **Reason**: Mechanical, one function with an example beside it.
- **Dependencies**:
- **Files**:
  - `src/format/price.ts`
  - `src/format/price.test.ts`
```

Also in that skill: the sentence that says anything unread "is dropped without an
error" now says that `orch atomize` warns about what looks like a header, a field or a
path; *Inputs* mentions `task_size`; "Pick the cheapest model" stays as a choice of
model and no longer hints at a size.

In `internal/skills/orch-tasks/SKILL.md`, step 3: `orch validate` can print advice and
still exit 0, and advice is to be read. Split a task that is too big in its spec and
run steps 1 and 2 again. For a task already in `tasks.json`, shorten its list with
`orch task edit --id F1.1.T1 --files a,b` too, because `orch atomize` keeps an existing
task's files; without that the same advice comes back.

Done when: these tests pass and were seen failing first —
in `internal/cli/skills_contract_test.go`: the small example of the skill parses to
one task with no warnings and `graph.Advise` gives it none on a small route; the
skill names `task_size: small`, the limits it states are `graph.SmallMaxFiles` and
`graph.SmallMaxHours`, and the five steps come in order; `orch-tasks` names
`orch task edit`;
and `TestTheOrchSpecExampleAtomizesCleanly`,
`TestEmbeddedSkillsOnlyNameCommandsThatExist` and `internal/skills` pass unchanged.

Verify: `go test ./internal/skills/... ./internal/cli/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: The text decides how every later plan is cut; its content is agreed and listed here.
- **Dependencies**: F28.3.T1, F28.4.T1
- **Files**:
  - `internal/skills/orch-spec/SKILL.md`
  - `internal/skills/orch-tasks/SKILL.md`
  - `internal/cli/skills_contract_test.go`

## F28.5 — Package: the IDE shows it

### F28.5.T1 — The dashboard API says the size and the advice

In `internal/dashboard/view.go`, `loadView` loads the router once (`router.Load`) and
keeps each task's size and `graph.Advise` of the hydrated tasks; `task` puts them in
the payload as the *Contracts* section says, with `omitempty` and after the fields of
today. Not in `loadTasks`: the portfolio row uses it and must stay cheap. A router
that does not load leaves the sizes out and keeps `estimate.missing`: the page still
opens.

A client's view (`withoutQuestion`) drops both, as it drops the refused calls: they
are about the operator's plan.

In `internal/dashboard/budgetroutes.go`, `routeRow` gets `task_size` and, for a small
route, `skills_off` from `providers.SkillsOff`.

Done when: these tests pass and were seen failing first —
in `internal/dashboard/tasksize_test.go`: a task on a small route has `task_size`, and
its advice has the kind, the value and the limit; the same task on a normal route has
neither key in the JSON; a task the database calls done has no advice even when
`tasks.json` says todo; a broken `model_router.yaml` still answers 200; a client gets
neither field; the portfolio row does not read the router;
in `internal/dashboard/budgetroutes_test.go`: a small pi route answers `small` and
`all`, a small gemini route `small` and `none`, and a normal route has neither key;
and the existing tests of the package pass unchanged.

Verify: `make web && go test ./internal/dashboard/... -race && make lint`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Two additive fields on payloads that already have the pattern.
- **Dependencies**: F28.2.T1, F28.3.T2
- **Files**:
  - `internal/dashboard/view.go`
  - `internal/dashboard/budgetroutes.go`
  - `internal/dashboard/budgetroutes_test.go`
  - `internal/dashboard/tasksize_test.go`

### F28.5.T2 — A task shows its size and its advice

*Main entry.* Add the two optional fields to `Task` in
`desktop/frontend/src/api.ts`, with the comment the others have about an older orch.
Write the logic in a pure `src/taskSize.ts`: whether a task is small, and its advice as
sentences in the app's language. A kind it does not know shows as the kind itself, so a
newer orch on a server is never silent.

In `shell/Tasks.tsx`, `StateChips` draws a neutral *Small* chip and, when there is
advice, an amber *Review* chip with the sentences on hover, in the list and in the
kanban. `TaskCard` shows the row of chips only when it has one; count the new ones. In
`shell/TaskPage.tsx`, a note with `role="note"`, like that of a blocked task, lists the
sentences, and `TaskProperties` gets a *Task size* row for a small task, after the
model.

| Key | en | es | pt |
|---|---|---|---|
| `tasks.size.small` | Small | Pequeña | Pequena |
| `tasks.size.label` | Task size | Tamaño de tarea | Tamanho da tarefa |
| `tasks.advice.chip` | Review | Revisar | Revisar |
| `tasks.advice.title` | Before running it | Antes de ejecutarla | Antes de executá-la |
| `tasks.advice.files` | Names {value} files; a small task names up to {limit}. | Nombra {value} archivos; una tarea pequeña nombra hasta {limit}. | Nomeia {value} arquivos; uma tarefa pequena nomeia até {limit}. |
| `tasks.advice.estimate` | Estimated at {value}; a small task takes up to {limit}. | Estimada en {value}; una tarea pequeña toma hasta {limit}. | Estimada em {value}; uma tarefa pequena leva até {limit}. |
| `tasks.advice.missing` | No estimate: its agent gets the default time limit. | Sin estimación: su agente recibe el límite de tiempo por defecto. | Sem estimativa: o agente recebe o limite de tempo padrão. |

The hours go through `fmt.unit`, as the *Estimate* row does.

Done when: these tests pass and were seen failing first —
in `src/taskSize.test.ts`: the three sentences in the three languages with their
numbers; an unknown kind; no fields gives not small and no sentences;
in `src/shell/Tasks.size.test.tsx`: the list and the kanban show both chips, with the
sentences on hover; a task without the fields shows no chip and no empty row;
in `src/shell/TaskPage.size.test.tsx`: the note and the *Task size* row are there for a
small task with advice, and neither for a task without the fields.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Three known surfaces and a small pure module; the words are given.
- **Dependencies**: F28.5.T1
- **Files**:
  - `desktop/frontend/src/api.ts`
  - `desktop/frontend/src/taskSize.ts`
  - `desktop/frontend/src/taskSize.test.ts`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/Tasks.size.test.tsx`
  - `desktop/frontend/src/shell/TaskPage.tsx`
  - `desktop/frontend/src/shell/TaskPage.size.test.tsx`
  - `desktop/frontend/src/i18n/parts/tasks.ts`

### F28.5.T3 — The project's settings list its routes with their size

*Main entry.* No screen of the desktop lists the routes. Add a *Routes* section to
`ProjectSettings` (`desktop/frontend/src/shell/ProjectPanels.tsx`), under the values of
`config.yaml`. It is its own component, `shell/RouteList.tsx`, and reads
`${projectBase(project)}/api/router`, so it works for a server's project too.

One row per route, in the order of the answer: the key, its backend, and *Small* or
*Normal*; the `cli_model` on hover. Under a small route whose skills stay on, one line
says so. A button opens `model_router.yaml` in the editor through `onOpenFile`, as the
one for `config.yaml` does, when the file is inside the folder. The section only shows:
the size is changed in the file. When the answer has an `error`, show it instead of an
empty list. An orch that does not send `task_size` runs every route as normal, so
*Normal* is right there.

The type of the answer and the text of a row live in a pure `src/routeList.ts`.

| Key | en | es | pt |
|---|---|---|---|
| `shell.routes.title` | Routes | Rutas | Rotas |
| `shell.routes.small` | Small | Pequeña | Pequena |
| `shell.routes.normal` | Normal | Normal | Normal |
| `shell.routes.skills_on` | {backend} cannot turn skills off: they stay on. | {backend} no puede apagar los skills: siguen activos. | {backend} não consegue desligar os skills: eles continuam ativos. |
| `shell.routes.skills_partial` | {backend} turns off only the skills it takes from other CLIs. | {backend} apaga solo los skills que toma de otros CLI. | {backend} desliga só os skills que usa de outros CLIs. |
| `shell.routes.none` | This project has no routes. | Este proyecto no tiene rutas. | Este projeto não tem rotas. |

Done when: these tests pass and were seen failing first —
in `src/routeList.test.ts`: small, normal, and each value of `skills_off`; a row with no
`task_size` is normal and has no line about skills;
in `src/shell/RouteList.test.tsx`: the rows of an answer with one small and one normal
route; the error of an answer is shown; the button opens the file with its path inside
the folder, and is not there when the file is outside; another project's answer that
arrives late is not drawn.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: A read-only list over an endpoint that exists, beside a panel to imitate.
- **Dependencies**: F28.5.T1
- **Files**:
  - `desktop/frontend/src/routeList.ts`
  - `desktop/frontend/src/routeList.test.ts`
  - `desktop/frontend/src/shell/RouteList.tsx`
  - `desktop/frontend/src/shell/RouteList.test.tsx`
  - `desktop/frontend/src/shell/ProjectPanels.tsx`
  - `desktop/frontend/src/i18n/parts/shell.ts`

### F28.5.T4 — The run panel says what is worth reviewing before *Start run*

*Main entry*, for one new prop; the rest is in the lazy chunk of `RunPanel`.

While no run is going, `desktop/frontend/src/shell/RunPanel.tsx` shows one line under
its header: how many tasks are in `todo`, how many of them are small, and the ones with
advice, each a button that opens the task (`onOpenTask`), up to five and then "+N".
`todo` is what `orch run` starts from, and it needs no request: `useRunData` reads the
estimate only once a run exists, so before the first run there would be nothing.

The line is there only when a `todo` task is small or has advice: a project with
neither sees the panel of today. It informs and does not block: *Start run* works as
before.

The count is a pure `src/nextRun.ts`, over the project's tasks. `RunPanel` gets a prop
`tasks`, which `shell/Tasks.tsx` passes with the tasks it already has.

| Key | en | es | pt |
|---|---|---|---|
| `runfeed.next.todo` | To do: {count} (small: {small}) | Por hacer: {count} (pequeñas: {small}) | A fazer: {count} (pequenas: {small}) |
| `runfeed.next.review` | Review first: | Revisar antes: | Revisar antes: |

Update `desktop/README.md` for the phase: in item 14 of *Use*, this line and the two
chips; and where it describes the right panel's settings, the list of routes.

Done when: these tests pass and were seen failing first —
in `src/nextRun.test.ts`: only `todo` tasks count; small ones and advised ones; none of
either gives nothing to show;
in `src/shell/RunPanel.next.test.tsx`: the line before a run, and a press on a task
opens it; seven advised tasks show five and "+2"; no line while a run goes, with no
`tasks` prop, or when nothing is small or advised; *Start run* still starts at once.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One line over data the view already has, and the README of the three screens.
- **Dependencies**: F28.5.T2, F28.5.T3
- **Files**:
  - `desktop/frontend/src/nextRun.ts`
  - `desktop/frontend/src/nextRun.test.ts`
  - `desktop/frontend/src/shell/RunPanel.tsx`
  - `desktop/frontend/src/shell/RunPanel.next.test.tsx`
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/i18n/parts/runfeed.ts`
  - `desktop/README.md`

## F28.6 — Package: the manuals

### F28.6.T1 — The three manuals explain small tasks

In `docs/MANUAL.en.md`, `docs/MANUAL.es.md` and `docs/MANUAL.pt.md`, with the same
content in each language. The source is `docs/CONFIG.md` (the part on `task_size` and
the table of skills) and the `validate` row of `docs/CLI.md`, as F28.1.T1, F28.2.T1 and
F28.3.T2 left them. Add no fact that is not there.

Two edits per manual. Where it explains the routes, after the paragraph on failover, a
paragraph *Small tasks* with a `pi` route as the example: what `task_size: small` does
to the plan, to the prompt and to the skills, and a link to the table in
`docs/CONFIG.md`. Where it explains `orch validate`, one sentence: it also prints
advice about size and missing estimates, which does not change the exit code.

There is nothing to test: it is text. Done when the three files have both edits, in the
same place.

Verify: `rg -c "task_size: small" docs/MANUAL.en.md docs/MANUAL.es.md docs/MANUAL.pt.md`
names the three files.

- **Model**: claude/haiku
- **Estimate**: 1h
- **Reason**: Mechanical: two short passages in three languages, from text that already exists.
- **Dependencies**: F28.2.T1, F28.3.T2
- **Files**:
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`

## Manual check

For the maintainer, on a Mac, in a packaged build. Agents do not open the app. Steps 4,
5 and 6 spend tokens or the local model's time.

1. Open a project that has no `task_size`. Its tasks, its run panel and `orch validate`
   are as before, except for a mark on tasks with no estimate. `orch validate` ends with
   the same exit code as before.
2. Add `task_size: small` to a route in `model_router.yaml`. In the right panel's
   settings, the route says *Small*. Write `task_size: big`: the list shows the error with
   the name of the route. Undo it.
3. Give a task of that route five files and 2 h. It shows *Small* and *Review* in the
   list, in the kanban and on its page, with both reasons, and the run panel names it
   before *Start run*. `orch validate` says the same and `echo $?` prints 0. Change the
   app's language to Spanish and to Portuguese and read the same screens.
4. Run one small task on a `pi` route. Its prompt, in
   `.orchestrator/state/<project>/prompts/<run>/<task>.txt`, has the task's section and no
   other task's text. The agent does not open the spec file.
5. In a project with a skill of its own, run one on `codex`, `opencode` and `claude`, and
   ask in the task that the agent list the skills it sees: none, neither yours nor the
   project's. On `muse`, compare the line `Skills: N loaded` of the task's
   log with that of a normal route. This row of the table was not measured.
6. Give the same feature to the old `orch-spec` skill and to the new one, in two copies of
   a project with a small route, and compare the two plans with `orch validate`: the new
   one has no advice, and its hard parts are on Claude or Codex.
7. Write a spec with `- **Model:** x`, `- Estimate: 1h` and a path with no backticks, and
   run `orch atomize --file` on it: one warning for that task, with the three lines and the
   correct form.
8. Repeat steps 2 and 3 in a project on a server with this orch, and open one on a server
   with an older orch: its routes say *Normal*, and nothing else changes.
