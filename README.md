<p align="center">
  <img src="logos/export/logo.svg" alt="orch — task orchestrator" width="360" />
</p>

# orch

**Plan the work as a graph of tasks, then let your local AI coding CLIs build it in parallel.**

orch reads a `tasks.json` dependency graph and dispatches each ready task to
the coding agent CLI you route it to (`claude`, `codex`, `opencode`, `gemini`,
`agy`, `muse`, `pi` or any ACP agent), on your machine, with your own logins and keys. It is
one Go binary with no daemon and no hosted service, plus an optional macOS
desktop app built on it.

- **The task graph is the contract.** `tasks.json` is static input: tasks,
  dependencies, the model each one runs on. Runtime state lives in a local
  SQLite database, so the plan never gets rewritten under you.
  `orch validate` and `orch graph` check and draw it before anything runs.
- **Rule-based routing across providers.** A task names a model, and
  `model_router.yaml` maps it to a CLI and model, with tiers and escalation.
  A per-provider token window (`budgets.yaml`) holds a provider's tasks back
  before you hit its limit.
- **A cost estimate before the run.** `orch estimate` lists the tasks the next
  `orch run` would dispatch, their cost per provider and the wall time, from
  this project's own past spend.
- **A second opinion from another provider.** With `verify.enabled`, each
  finished task runs the repository's checks in its worktree and is then
  reviewed, read-only, by a different CLI from the one that wrote it, before
  anything is pushed.
- **A page for whoever you build for.** `orch publish` writes a read-only
  progress page (phases, blockers, ETA) as a static site, and `orch report pdf`
  writes it as a one-page PDF. No log, prompt or diff ever reaches it.

<!-- TODO: GIF of the full loop, recorded by the maintainer -->

Site: [tryorch.us](https://tryorch.us)

---

## Install

orch runs on **Linux and macOS** (`amd64` and `arm64`). See
[Supported platforms](#supported-platforms).

**Script:**

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
```

It downloads the tarball for your OS and architecture from the latest GitHub
release, checks it against the release's `checksums.txt` and installs `orch` to
`~/.local/bin` (`INSTALL_DIR=...` to change it). When the checksum is missing
or does not match, it stops and installs nothing. With the GitHub CLI
installed, `ORCH_VERIFY_ATTESTATION=1` also checks the release's build
provenance with `gh attestation verify`.

**Release tarball:** download one from the
[Releases page](https://github.com/Guria-Studio/orch/releases) and put `orch`
on your `PATH`. Every archive has a build provenance attestation:

```bash
gh attestation verify orch_vX.Y.Z_linux_amd64.tar.gz --repo Guria-Studio/orch
```

See [docs/RELEASING.md](docs/RELEASING.md#verifying-a-release) for the full check.

**Updating:** `orch upgrade` installs the latest release over the running
binary, after checking it against `checksums.txt`.

**From source** (`go install`, Go 1.25 or newer) builds the CLI without the web
bundles. `orch dashboard` and `orch publish` need them, so use the script or a
tarball unless you build with `make build` in a checkout.

```bash
go install github.com/Guria-Studio/orch/cmd/orch@latest
```

You also need at least one of the agent CLIs installed and logged in, and `git`.

## Quick start

```bash
cd my-project                        # a git repository
orch start "what you want to build"
```

`orch start` sets up an orch project if there is none, installs the planning
skills, and hands the terminal to `claude` (or `codex`) to plan the idea with
you. When the planner exits, orch validates the plan, prints its estimate and
offers to run the first tasks with the dashboard open. `--no-run` stops after
the estimate.

The same steps by hand:

```bash
orch init                 # scaffold .orchestrator/ (--template <name> for one of five templates)
orch validate             # check tasks.json against the router
orch estimate             # what the next run would dispatch, cost and take
orch run                  # dispatch every ready task, in parallel
orch dashboard            # watch the agents, review their work, share a live link
orch publish              # write the progress page as a static site
```

The [manual](docs/MANUAL.en.md) walks through all of it
([español](docs/MANUAL.es.md), [português](docs/MANUAL.pt.md)), and
[docs/CLI.md](docs/CLI.md) has every command and flag.

---

## Supported platforms

| | Supported | Notes |
|---|---|---|
| CLI on Linux | Yes | `amd64`, `arm64` |
| CLI on macOS | Yes | `amd64`, `arm64` |
| CLI on Windows | **No** | The engine uses Unix process groups and signals, so it does not compile for Windows, and no Windows build is released. WSL is a Linux install. |
| Desktop app | macOS 12 or newer | Universal (Apple silicon and Intel). No Linux or Windows build. |

---

## Desktop app (macOS)

The desktop app is an IDE for orch projects: a project's tasks with a run
panel (start and stop `orch run` on this Mac or on a server), a *Plan* entry
that walks an agent through orch's planning pipeline, conversations with
Agent Client Protocol agents (Claude, Codex, Gemini, OpenCode…) beside the
code, a file tree and editor, source control, terminals, and folders on remote
machines over your own `ssh`.

**Install.** Releases attach a signed and notarized DMG,
`orch-desktop_<tag>_macos_universal.dmg`: open it and drag orch to
Applications. From v0.42.0 the app downloads new versions by itself and installs
them when you quit; turn that off in *Settings > General > Updates > Download
updates automatically*. If the latest release has no DMG yet, build it as
[desktop/README.md](desktop/README.md) explains.

The app bundles its own `orch`, stamped with the app's version, and uses it
for its runs and conversations; it does not need, or touch, an `orch` on your
`PATH`. [desktop/README.md](desktop/README.md) covers everything else: what
the window lets in, remote servers, and the app's own network calls.

---

## Security model

**orch runs coding agents unattended, with your permissions.** Read this before
your first `orch run`.

Every agent runs as you, in the task's working directory (its own git worktree
when `dispatch.worktree_mode` is on, as the project templates set it). It
**inherits your full environment**: the engine starts each CLI with
`os.Environ()`, so API keys, tokens and anything else exported in your shell
are visible to the agent. Each CLI is started in a mode that does not stop to
ask for approval, because nobody is there to answer:

| CLI | How orch launches it | What that means |
|---|---|---|
| `claude` | `-p --permission-mode acceptEdits --add-dir .` | Edits files without asking; runs a shell command only when the project's Claude settings allow it. `orch claude-permissions` adds the rules orch's agents need to `.claude/settings.json`, after asking. |
| `codex` | `exec --approve-for-me` (implies codex's workspace-write sandbox) | No approval prompts. Writes are limited by codex's own sandbox to the worktree, `/tmp` and the directory of orch's database. |
| `opencode` | `run --auto` | Approves every permission its own config does not deny. |
| `gemini` | `-p`, with `GEMINI_CLI_TRUST_WORKSPACE=true` in its environment | Accepts the fresh worktree as trusted; what it then lets the agent run is gemini's own default. |
| `agy` | `--print` | Headless, it runs only the commands allowed in its own settings and refuses the rest. `orch agy-permissions` adds the rules orch's agents need, after asking; agy keeps them in your home directory, so they apply to every agy session. |
| `muse` | `exec --approval-mode never --disable-sandbox` | No approvals and no sandbox of its own. |
| `pi` | `--mode json --no-extensions`, with `PI_OFFLINE=1` | pi has no permission prompts and no sandbox: its tools run unasked. The project's `.pi/extensions` are not loaded. |
| `acp` | `orch acp run --agent <id>` | Any Agent Client Protocol agent through orch's bridge, which answers each permission request with "allow once". |

**Optional sandbox.** `dispatch.sandbox: true` confines every agent with
Landlock: read-write only its worktree, the project's database, its CLI's
config and `/tmp`; read-only the system and the toolchains on `PATH`; nothing
else in your home directory. It is **opt-in, Linux 5.19 or newer only, and
filesystem-only**: it does not restrict the network or the environment. On a
machine that cannot enforce it, `orch run` refuses to start rather than run
unconfined. See [docs/CONFIG.md](docs/CONFIG.md).

Report a vulnerability as [SECURITY.md](SECURITY.md) explains; please do not
open a public issue for it.

---

## Network calls

orch itself (not the agents it starts, which talk to their own providers)
makes these calls:

| What | Where | When | Turn it off |
|---|---|---|---|
| New-release check | `api.github.com` (orch's releases) | At most once a day, cached in `~/.orch`; unauthenticated, nothing about you or the project is sent | `ORCH_NO_UPDATE_CHECK=1` |
| Critical-release gate | the same cached check | `orch run` and `orch dashboard` refuse to start on a version older than a release marked critical; offline, they start anyway | `ORCH_NO_UPDATE_CHECK=1`, or `--skip-update-check` once |
| Agent CLI version check | `registry.npmjs.org` | `orch doctor`, `orch run` and the dashboard compare each agent CLI with its latest release, once a day per package | `update.check_clis: false`, or `ORCH_NO_UPDATE_CHECK=1` |
| Desktop app update check | `github.com` (the newest release's `desktop.json`) | About once a day. When a newer app is out it downloads it from the same release (unless *Download updates automatically* is off) and installs it when you quit | *Settings > General > Updates*, or `ORCH_NO_UPDATE_CHECK=1` |
| Error reports | [The orch collector](docs/TELEMETRY.md#the-orch-collector) in published builds from v0.43.0 on, or yours | Only after orch told you once, when it fails: the kind of failure, orch's own function names, its version, your system and a random number. Never your code, prompts, names or paths. | *Settings* in the app, `orch telemetry off`, or `DO_NOT_TRACK=1`; a project can only turn it off |
| Usage ping | a collector you name | Off unless you write it in `~/.orch/telemetry.json`: which command ran, how long, and whether it worked | Leave it off |
| `orch publish --to cloud` | a Cloudflare Worker in **your own** Cloudflare account, deployed by `orch cloud setup` | Only when you run it | Do not use it; `orch publish` writes a folder or a `gh-pages` branch instead |

Other traffic happens only when you configure it: `git push` and `gh`/`glab`
for pull requests, Slack or Discord webhooks, and a Cloudflare quick tunnel or
Tailscale when you share a live dashboard link. Details:
[docs/TELEMETRY.md](docs/TELEMETRY.md).

---

## Configuration

`orch init` writes `.orchestrator/config.yaml`; every key is in
[docs/CONFIG.md](docs/CONFIG.md). Routing lives in `model_router.yaml` and
spend guardrails in `budgets.yaml`. orch also serves its tasks to MCP-capable
agents with `orch mcp` ([docs/MCP.md](docs/MCP.md)).

---

## How orch compares

orch is one of several open-source tools for running CLI coding agents in
parallel. Each project's description below is its own, from its GitHub page.

| Project | What it says it is | License |
|---|---|---|
| [Multica](https://github.com/multica-ai/multica) | A team workspace for coding agents: one shared board, self-hostable | see its repository |
| [Vibe Kanban](https://github.com/BloopAI/vibe-kanban) | A board for Claude Code, Codex or any coding agent | Apache-2.0 |
| [Agetor](https://github.com/alamops/agetor) | A local-first kanban running CLI agents in parallel, each in its own git worktree | MIT |
| [Claude Squad](https://github.com/smtg-ai/claude-squad) | Manage multiple AI terminal agents | AGPL-3.0 |
| [Orca](https://github.com/stablyai/orca) | Run a fleet of agents with your own subscription, on desktop, mobile and a remote runtime | MIT |
| **orch** | A task-graph orchestrator for local agent CLIs: a CLI, a web dashboard, and a macOS desktop app | MIT |

What orch puts at the center: the static task graph, a cost estimate before a
run, a per-provider budget that holds tasks back, review by a second provider
before the push, and a read-only progress page or PDF for the person the work
is for.

### Why not Orca?

orch's desktop app takes its inspiration from [Orca](https://github.com/stablyai/orca)'s
IDE, down to its dark palette and chrome sizes, and that credit is due. If an
agent IDE is what you want, try Orca. orch's angle is the work around the
agents rather than the IDE itself: a task graph you can review before anything
runs, estimates, verification by a different provider, and a page for your
client. Its desktop app is a Go and Wails app over the same `orch` binary, and
nothing in orch asks for an account.

---

## Documentation

- [Manual](docs/MANUAL.en.md) · [Manual en español](docs/MANUAL.es.md) · [Manual em português](docs/MANUAL.pt.md)
- [CLI reference](docs/CLI.md): every command and flag
- [Configuration](docs/CONFIG.md): every `config.yaml` key
- [MCP server](docs/MCP.md): orch's tools for MCP-capable agents
- [Network calls and telemetry](docs/TELEMETRY.md)
- [Releases and verifying them](docs/RELEASING.md)
- [Desktop app](desktop/README.md)
- [How pull requests are reviewed in CI](docs/CI-REVIEW.md)
- [Developer notes](CONTRIBUTING.md)

## Contributing

Development happens on the `develop` branch: open pull requests against it.
[CONTRIBUTING.md](CONTRIBUTING.md) explains the setup, tests and conventions,
and [CODE_OF_CONDUCT.md](CODE_OF_CONDUCT.md) applies in all community spaces.

## Credits

- The desktop app's look and IDE layout are inspired by
  [Orca](https://github.com/stablyai/orca) (MIT).
- Third-party code and its licenses: [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

## License

[MIT](LICENSE).

orch is a non-commercial project: there is no company behind it and no paid
plan, and one person maintains it. The MIT license still allows anyone to use
it commercially, and that is fine.
