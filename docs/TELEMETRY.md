# Network calls and telemetry

This page lists every request orch itself makes over the network, when it
makes it, what it sends, and how to turn it off. It is checked against the
code (`internal/update`, `internal/telemetry`, `desktop/updates.go`,
`desktop/usage_claude.go`); if this page and the code disagree, the code is
the truth and this page is the bug.

Short version: **orch sends nothing about you or your projects anywhere by
default.** It does read public release metadata from GitHub and npm at most
once a day, to tell you an update is out. `ORCH_NO_UPDATE_CHECK=1` turns all
of that off.

---

## Calls orch makes on its own

| Call | When | What it sends | Turn it off |
|---|---|---|---|
| **orch release check** — `GET https://api.github.com/repos/Guria-Studio/orch/releases?per_page=20` | At most once a day (cached in `~/.orch/update-check.json`), for: the new-release notice after a command run at a terminal; the critical-release gate of `orch run`, `orch dashboard` and `orch bench`; the dashboard's What's new page | An unauthenticated GET. No token, no identifier, no project data; only what any HTTP request carries (your IP address, Go's default `User-Agent`) | `ORCH_NO_UPDATE_CHECK=1` (notice, gate and What's new). The notice alone is also skipped when `CI` is set, with `--json`, on a dev build, when stderr is not a terminal, and for `mcp`, `task-status`, `workspace`, `completion` and `help`. `--skip-update-check` lets one gated command start past a critical release |
| **Agent CLI version check** — `GET https://registry.npmjs.org/<package>/latest` | `orch doctor`, `orch run` and the dashboard's Tools page, at most once a day per package (cached in `~/.orch/cli-versions.json`), for the agent CLIs published on npm (claude `@anthropic-ai/claude-code`, codex `@openai/codex`, gemini `@google/gemini-cli`, opencode `opencode-ai`, pi `@mariozechner/pi-coding-agent`) | An unauthenticated GET of the package name. Nothing about the project | `update.check_clis: false` in `config.yaml`, or `ORCH_NO_UPDATE_CHECK=1`. `ORCH_NPM_REGISTRY` points it at a mirror |
| **Desktop app update check** — `GET https://github.com/Guria-Studio/orch/releases/latest/download/desktop.json`, redirected to GitHub's file servers | About once a day, from the app, also with its window closed; after a failure again in an hour, and up to 4 times a day while the newest release has no manifest (kept in `~/Library/Application Support/orch/updates/state.json`). It shows a notice with a link, and a newer app the running one can replace is downloaded from that release, verified and installed when the app quits (with *Download updates automatically* off, nothing is downloaded or installed until you ask) | An unauthenticated GET. No token, no identifier, no project data | Settings → General → Updates → *Update check* Off (*Check now* still asks), or `ORCH_NO_UPDATE_CHECK=1`. A dev build never asks |

The release and registry checks time out quickly (2 s for the notice and the
CLI versions, 3 s for the gate, 5 s per HTTP request) and a failure is never
an error: offline, the gate lets the command start and the notice prints
nothing. A failed check is still recorded, so an offline machine waits out the
timeout once a day, not on every command.

A release whose notes carry `<!-- orch:critical -->` is **critical**: `orch run`,
`orch dashboard` and `orch bench` on an older release refuse to start until you
run `orch upgrade` or pass `--skip-update-check`. Not knowing (offline, GitHub
down, a dev build) never blocks.

## Calls you ask for

These only happen when you run the command or set the key; each talks to the
service you named.

| What | Talks to | Sends |
|---|---|---|
| `orch upgrade` | `api.github.com` (the release list) and `github.com/Guria-Studio/orch/releases/download/…` (the archive and `checksums.txt`) | Unauthenticated GETs |
| Notifications (`notify.slack_webhook`, `notify.discord_webhook`) | The webhook URL you configured | The notification text: task ids, titles and statuses of your project |
| `orch publish --to cloud`, `orch cloud setup` | The Worker URL in `~/.orch/credentials` (docs/CLOUD.md); setup runs `npx wrangler` against your Cloudflare account | The stakeholder snapshot of the project |
| `orch dashboard --tunnel` / `tunnel.enabled` | Cloudflare, through the `cloudflared` binary (a quick tunnel) | The dashboard's traffic, while the tunnel is up |
| `orch export clickup` | `api.clickup.com` with your token | The tasks being exported |
| Findings sent from the review queue (`orch findings`, docs/DOGFOODING.md) | GitHub, through your `gh` login | The finding you reviewed, as an issue on the orch repository |
| Pull requests and CI polling (`vcs.auto_pr`) | GitHub or GitLab, through `gh` / `glab` and `git push` | Your branches and PRs, as those tools always do |
| `verify.app.url` | The URL you configured (normally your own app on localhost) | A GET to see if the app is up |
| Desktop: Claude live usage (Settings, off by default) | `GET https://api.anthropic.com/api/oauth/usage` with Claude Code's own login token, at most once a minute | The token, read for each request and never stored; only the percentages and reset times are kept |
| Desktop: remote servers | The servers you added, over `ssh` | Whatever you run there |

The agent CLIs orch dispatches (claude, codex, opencode, gemini, agy, muse, pi,
or an ACP agent) talk to their own model providers with your prompts and code;
that is their traffic, under their own terms, not orch's.

## Telemetry: nothing is sent today

No release build has a collector built in, so nothing leaves your computer
unless you name one yourself. There are two separate things, and turning one on
never turns on the other:

- **The usage ping**, described below. It is off unless you write `usage: true`
  and a `usageEndpoint` yourself.
- **Error reports**, about orch's own failures: a crash or a recovered panic, a
  `run` that cannot start and an `upgrade` that fails. From the desktop app: a
  crash or a recovered panic, an error in its window and an update of the app
  that fails. An `upgrade`, its check or an update that fails for want of the
  network is not reported: that is your network, not orch. None leaves until the conditions under `orch telemetry` hold.

Your choice is per computer, in `~/.orch/telemetry.json`, and covers every
project you run orch on here. To get the usage ping at your own collector:

```json
{
  "usage": true,
  "usageEndpoint": "https://your-collector.example/collect"
}
```

| Field | What it is | Written by |
|---|---|---|
| `version` | The file's format, `1` | orch |
| `enabled` | `false` turns everything off, the usage ping too. Absent, error reports count as on; it never turns the usage ping on | `orch telemetry on` / `off`, or the app |
| `noticeVersion`, `noticeShownAt` | Which [notice](#the-notice) about error reports you were shown, and when. No error report may leave without it | orch, when it shows the notice in a terminal or you close the app's card |
| `endpoint` | Your own collector of error reports, as a DSN (`https://key@host/project-number`). Anything else there is refused, and `orch telemetry status` and `orch doctor` say so | you |
| `usage`, `usageEndpoint` | Turn the usage ping on, and where it goes | you |

orch reads the file only when it is yours and nobody else can write it (nor
`~/.orch`); otherwise nothing is sent, and `orch doctor` says why. What it
writes is mode `0600`, and the fields it does not know are kept.

### `orch telemetry`

| Command | What it does |
|---|---|
| `status` (`--json`) | Whether error reports are on, whether one may leave from here now and if not why, whether the usage ping is on, and the install number |
| `on` | Turns error reports on. It prints the [notice](#the-notice) when that is still due, and counts as having shown it |
| `off` | Turns everything off, then deletes pending reports, crash files and the install number |
| `show` | Prints the last error report sent from this computer, exactly as it left |
| `reset` | Changes the install number and drops pending reports, which carry the old one |

`on`, `off` and `reset` ask for a person: they refuse without a terminal, and
inside anything orch started (a task's agent, a hook, a run). What waits to be
sent and the last report are under `~/.orch/telemetry/`.

### The notice

Before any error report leaves, you are told once:

> Anonymous error reports. When orch fails, it sends what failed and where
> inside orch. Never your code, prompts, names or paths. You can turn this off
> any time in Settings.

In a terminal it is one line on stderr, after the command, ending in
`` `orch telemetry off` turns it off. ``; nothing is sent in that run. It is
only written when a person is reading: not with `--json`, in CI, without a
terminal or inside something orch started. Where nobody reads it, it is not
shown and nothing is sent. It appears only in a build that has somewhere to
send reports, so no release shows it today.

In the desktop app it is a card, not a dialog, with *See what is sent*, *Got it*
and *Turn off*. Nothing is sent until one of the last two closes it; hiding the
window or quitting does not. Terminal and app read the same file, so you are
asked once, in whichever comes first.

The app's Settings → General → *Anonymous error reports* has the switch, the
reason when nothing can be sent, the last report sent exactly as it left, and
the install number with a reset. It is your choice on this computer, and orch on
your [servers](#servers) follows it.

An error report may leave only when all of this holds: there is a collector
(built in, or your `endpoint`), the binary is a release and not a development
or test build, `CI` is not set, `DO_NOT_TRACK` is not set, `enabled` is not
`false`, you have been shown the current notice (on a [server](#servers), a
connected computer may stand for that), no connected computer said no, and no
project here says `enabled: false`.

### Servers

orch on your servers follows your choice while the app is connected to them. If
any connected computer, or the server itself, says no, nothing is sent from
there.

- The app tells the server's orch over the ssh connection it already has: when
  it connects, at once when you change the setting in the app, and within about
  15 seconds after a change made in a terminal. It writes no file on the server,
  and the server's orch keeps the answer in memory only.
- The app says **yes** only when you were shown the notice on that computer and
  left error reports on; **no** when you turned them off, `DO_NOT_TRACK` is set
  there or the file cannot be read; and nothing otherwise.
- The server's own file and environment apply first: no computer can turn
  reporting on where the server says off. A yes does stand for the notice not
  shown on the server, and a server where you saw the notice in a terminal and
  left it on reports with no app connected.
- A yes lasts as long as the connection that said it: it ends when that closes
  or goes quiet for 15 seconds, as a sleeping computer's does. A no lasts until
  the same computer says yes, or the server's daemon exits.
- A no deletes the reports waiting on the server and its crash files. So does
  the end of the last yes, unless the server's own file shows the notice.
- A new daemon has heard nothing: it goes by the server's file until a computer
  answers, and keeps what was waiting for that first answer. A crash file of the
  server's daemon is good for a day: older, it is deleted, whatever the answer.
- On a server the daemon sends what waits, at each answer and about every 15
  seconds while a yes is held, with the same limits as below.
- `orch run` and the other orch processes on the server ask its daemon as they
  start (waiting at most a tenth of a second) and when an error happens (half a
  second). A daemon that does not answer in time is no permission. A process of
  another version than the daemon gets no answer and goes by the server's file,
  as one does with no daemon running.
- A program running as your user on the server can change your choice there, as
  it can edit the file; it can never override the server's own off.

An app or a server from before this sends and receives nothing of it.

What a report carries is the kind of failure, a code, orch's own function names
with their file and line, the version, the system, and the install number.
Never a message, a path, an argument or anything of a project. A mistake orch
explains to you is not reported: a bad flag, no project or no tasks yet,
another run holding the project.

Nothing is queued while reports may not leave. A crash is written by the Go
runtime to `~/.orch/telemetry/crash/`, a file per process that exists only when
a report could leave; it holds paths, is never sent, and the next command turns
it into a report and deletes it. Reports are sent after a command you are
reading at a terminal (by a running dashboard or daemon after a recovered
panic, and by a [server's](#servers) daemon on its own), at most once an hour,
waiting at most 2 seconds.

The desktop app is no project's, so only this computer's answer counts for its
own reports. It runs for days, so it sends on its own clock: a minute after it
starts and then every quarter of an hour, within the same once an hour and 2
seconds, never as it quits. Turning the switch off removes its crash file at
once.

- **The window.** An uncaught error, an unhandled rejection and a view that
  fails to render: the kind of error, and line and column in the app's own
  built scripts. Never the message, a URL or a component's name. Not reported:
  cancelled work, the browser's "ResizeObserver loop" notice, a call into the
  app's Go side that answered with an error, and anything thrown with no place
  in the app's scripts. At most 5 a minute, and the daily limit of 20 covers
  everything.
- **The app's updates.** The step (check, download, verify, install, replace)
  and a code. Not reported: your computer's own situation (no network, no
  permission, no room, a read-only disk), GitHub's request limit, a release
  without the app, Gatekeeper turned off, a macOS too old for the new version,
  a system tool that gave no answer, and an install that only had to wait.

**A project can only turn telemetry off**, for itself, in its `config.yaml`:

```yaml
telemetry:
  enabled: false
```

It holds in the project's subfolders and its task worktrees too.
`telemetry.enabled: true` and `telemetry.endpoint` in a project are ignored.
`orch doctor` and `orch config show` say so, `orch config set` and the
dashboard do not write them, and the first command you run at a terminal in a
project that still has `enabled: true` tells you once, unless you have already
chosen.

### `DO_NOT_TRACK` always wins

Setting the standard [`DO_NOT_TRACK`](https://consoledonottrack.com)
environment variable turns telemetry off whatever the files say. Its mere
presence is enough: any value other than `0` opts out.

### Exactly what one usage event carries

One JSON object, sent once per `orch` invocation, over HTTPS, as soon as the
command finishes:

| Field | Type | What it is |
|---|---|---|
| `install_id` | string | A random id generated once per machine/user account (see below): identifies an **installation**, never a person or a project. |
| `version` | string | The `orch` binary's own version (`orch --version`). |
| `os` | string | `runtime.GOOS`, e.g. `linux`, `darwin`. |
| `arch` | string | `runtime.GOARCH`, e.g. `amd64`, `arm64`. |
| `command` | string | Which subcommand ran, e.g. `status`, `run`, `dashboard token rotate`. Never its arguments or flag values. |
| `duration_ms` | integer | How long the invocation took, in milliseconds. |
| `success` | boolean | Whether it exited 0. |

**That is the whole list.** Never sent, on principle:

- A file path, a project id, or a project name.
- Anything from `tasks.json`: task ids, titles, models, specs.
- Prompt content, agent output, or log lines.
- Flag values or command arguments (only which subcommand ran).
- Hostname or anything else not listed above (an HTTP request necessarily has
  a source IP; orch puts nothing extra there beyond the JSON body).

### Onboarding milestones (#378)

Besides the per-command event, three **milestones** say how far a project got
from `orch init` to an agent finishing a task. Each is sent **at most once per
project**, with telemetry on, and only once the collector accepts it (a 2xx);
one reached while telemetry was off or the collector down goes out on a later
command. `.orchestrator/state/onboarding.json` records which went out, and the
template `orch init` scaffolded.

| `event` | Sent when | Extra field |
|---|---|---|
| `project_init` | the project exists | `template`: the template name, `blank`, or `unknown` for a project initialized before orch recorded it |
| `first_dispatch` | the project's first task went to an agent | `backend`: the backend's name, e.g. `claude` |
| `first_task_done` | an agent first finished a task successfully | none |

A milestone carries `install_id`, `version`, `os`, `arch`, `event` and, where
the table says so, `backend` or `template`. Nothing else, and none of the
"never sent" list above.

`orch doctor` shows the same progress as `onboarding.progress`, from the same
local state, whether telemetry is on or not.

### The install id

Generated once and stored at `~/.orch/install_id` (mode `0600`) the first time
telemetry actually sends an event. 16 random bytes, hex-encoded: not derived
from your hardware or hostname, not a secret. It lets a collector tell "the
same install reported N events" from "N installs reported once each". `orch
telemetry reset` changes it and `off` deletes it; a new one is made when
something next needs it.

### Failure is always silent

A telemetry send that fails (network down, collector unreachable, timeout)
never surfaces as an error, never changes the command's exit code, and never
prints anything. The command already finished by the time a report is
attempted.

### Implementation

`internal/telemetry` is the whole implementation: `Reporter.Report` builds the
`Event` above and POSTs it as JSON. `internal/cli.Run` calls it once per
invocation, after the command has returned, with the decision (you asked for
the usage ping, the project is not off, no `DO_NOT_TRACK`, and an endpoint set)
already resolved. Milestones need a project; a command run outside one reports only
itself. Whether an
error report may leave is `telemetry.MaySend`, over what
`internal/telemetry/choice` reads. Failures reach
`internal/telemetry/report`, which builds, queues and sends the reports, only
through `internal/telemetry/capture`, which asks that question first.
