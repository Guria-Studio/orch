# Network calls and telemetry

What orch sends over the network, when, and how to stop it. Telemetry comes
first: anonymous reports of orch's own errors. [Every other request](#other-network-calls)
follows, and the [usage ping](#the-usage-ping), which only you can turn on, is
last. If this page and the code (`internal/telemetry`) disagree, the code is
the truth and this page is the bug.

## Error reports

**Published builds from v0.43.0 on carry a collector**,
[the orch collector](#the-orch-collector). A build you make yourself (`make
build`, `go install`) carries none, and a pre-release such as `v0.43.0-rc1`
never reports. Nothing leaves before you have seen the [notice](#the-notice),
and then only under the conditions in [When](#when).

### The orch collector

The orch maintainers run it: a [GlitchTip](https://glitchtip.com) on their own
server. Reports are deleted after about 90 days. Your install number, with
nothing attached to it, can stay in the collector's database longer; ask and we
delete that too.

For a question, or to have your reports deleted, write to privacy@tryorch.us.
Send your install number, which every report carries: `orch telemetry status`
and the app's Settings show it, and a server has its own. It names an
installation, not a person. Copy it **before** you turn telemetry off, which
deletes it, or reset it, which makes a new one. Without it, nothing in a report
says it is yours: one can only be deleted if you can tell which it was, by its
time, orch's version and the kind of failure.

### What is sent

A report says that orch failed, and where inside orch:

- the kind of failure and a code, both from fixed lists;
- orch's own function names, with their file and line;
- orch's version, your operating system and processor;
- a random install number.

orch reports a crash, a panic it recovered from, a `run` that cannot start and
an `upgrade` that fails. A mistake orch explains to you is not reported: a bad
flag, no project or no tasks yet, another run holding the project. Nor is your
network: an `upgrade`, or its check, that fails for want of it.

From the desktop app:

- a crash or a recovered panic;
- an error in its window: an uncaught error, an unhandled rejection or a view
  that fails to render, with line and column in the app's own built scripts,
  never a message, a URL or a component's name. Not reported: cancelled work,
  the browser's "ResizeObserver loop" notice, a call into the app's Go side that
  answered with an error, and what has no place in the app's scripts;
- an update of the app that fails: the step and a code. Not reported: your
  computer's own situation (no network, no permission, no room, a read-only
  disk), GitHub's request limit, a release without the app, Gatekeeper turned
  off, a macOS too old for the new version, a system tool that gave no answer,
  and an install that only had to wait.

### What is never sent

- Your code, prompts, specs, task titles, agent output or log lines.
- Error messages.
- File paths, project names or ids, hostnames, user names.
- Flags and arguments.

As for any request, the collector sees your IP address. The orch collector is
set not to store it.

### When

Before the first report you are told once (the [notice](#the-notice)). Then a
report may leave only when all of this is true:

- there is a collector (built in, or your `endpoint`);
- orch is a released build, not a development or test one;
- neither `CI` nor `DO_NOT_TRACK` is set;
- you have not turned telemetry off, and no project here has;
- you have seen the current notice (on a [server](#servers), a connected
  computer may stand for that), and no connected computer said no.

Nothing is queued while reports may not leave. Reports are sent after a command
you are reading at a terminal, and right after a panic orch recovered from. A
server's daemon also sends on its own. A command or daemon working in a project
that turns telemetry off sends nothing, not even reports from other projects.

The desktop app is no project's: only this computer's answer counts for its own
reports. It runs for days, so it sends on its own clock, never as it quits, and
turning the switch off removes its crash file at once.

A `run` whose `config.yaml` cannot be loaded is not reported: orch cannot tell
whether that project turns reports off.

### How to turn it off

| Where | How |
|---|---|
| The desktop app | Settings → General → *Anonymous error reports* |
| A terminal | `orch telemetry off` |
| One project | `telemetry.enabled: false` in its `config.yaml` |
| Any program | Set `DO_NOT_TRACK` |

The app and `orch telemetry off` are the same switch: your choice on this
computer, in `~/.orch/telemetry.json`. Turning it off also turns the usage ping
off, and deletes the reports waiting, the last one sent, the crash files and the
install number.

**A project can only turn telemetry off**, for itself:

```yaml
telemetry:
  enabled: false
```

It holds in the project's subfolders and its task worktrees too.
`telemetry.enabled: true` and `telemetry.endpoint` in a project are ignored.
`orch doctor` and `orch config show` say so; `orch config set` and the
dashboard do not write them.

**`DO_NOT_TRACK` always wins.** orch honours the standard
[`DO_NOT_TRACK`](https://consoledonottrack.com) environment variable: set to
anything but `0`, even to nothing, it turns telemetry off whatever the files
say. The desktop app, opened from the Dock, reads it from your login shell as it
starts; if the shell fails or takes more than 5 seconds, the app has only the
environment it was opened with.

### `orch telemetry`

| Command | What it does |
|---|---|
| `status` (`--json`) | Whether error reports are on, whether one may leave from here and if not why, whether the usage ping is on, and the install number |
| `show` | Prints the last error report sent from this computer, exactly as it left |
| `on` | Turns error reports on. It prints the notice when that is still due, and counts as having shown it |
| `off` | Turns everything off, and deletes what is listed above |
| `reset` | Deletes the pending reports, which carry the old install number, and makes a new one unless telemetry is off |

`on`, `off` and `reset` ask for a person: they refuse without a terminal, and
inside anything orch started (a task's agent, a hook, a run). That guards
against accidents and is not a barrier: any program running as you can edit
telemetry's [files](#files-on-disk) and read the reports waiting there.

### The notice

> Anonymous error reports. When orch fails, it sends what failed and where
> inside orch. Never your code, prompts, names or paths. You can turn this off
> any time in Settings.

It appears only when there is somewhere to send reports. In a terminal it is one
line on stderr, after the command, ending in
`` `orch telemetry off` turns it off. ``; nothing is sent in that run. It is
written only when a person is reading: not with `--json`, in CI, without a
terminal or inside something orch started.

In the desktop app it is a card, not a dialog, with *See what is sent*, *Got it*
and *Turn off*. Nothing is sent until one of the last two closes it; hiding the
window or quitting does not. Terminal and app read the same file, so you are
asked once, in whichever comes first.

The app's Settings has the switch, why nothing can be sent when nothing can, the
last report sent exactly as it left, and the install number with a reset.

### Why nothing is sent

`orch telemetry status` says why. With `--json`, `reason` is one of these, or
empty when a report may leave. When several apply, the first one here is given.

| `reason` value | Meaning |
|---|---|
| `do-not-track` | `DO_NOT_TRACK` is set |
| `unreadable-choice` | `~/.orch/telemetry.json` cannot be read, others can write it, or it is inside the project you are in |
| `off` | You turned telemetry off |
| `connected-off` | A computer connected to this server's orch turned it off |
| `connected-silent` | This server's orch daemon did not answer in time |
| `project-off` | This project's `config.yaml` turns it off |
| `unreadable-project` | A project's `config.yaml` cannot be read, and may turn it off |
| `dev-build` | A development or test build |
| `ci` | `CI` is set |
| `no-destination` | No collector is built in, and your file names none |
| `bad-endpoint` | Your `endpoint` is not a DSN |
| `no-notice` | You have not been shown the notice |

## What a report carries, field by field

A report is a Sentry envelope: a line of header, a line about the item, and the
event. These are all its keys.

| Field | What it is |
|---|---|
| `header.event_id` | The report's random id |
| `item.type` | `event` |
| `item.length` | The event's size in bytes |
| `event_id` | The same random id |
| `timestamp` | When it failed, UTC, to the second |
| `platform` | `go`, or `javascript` for the app's window |
| `release` | orch's version, or `other` for a build between releases |
| `environment` | `production` |
| `level` | `error` |
| `user` | Holds the next field only |
| `user.id` | The install number, added as it is sent |
| `tags` | Holds the next four fields |
| `tags.component` | Which part of orch failed |
| `tags.os` | Operating system |
| `tags.arch` | Processor |
| `tags.code` | Why, when the kind alone does not say |
| `exception` | Holds the failure |
| `exception.values` | A list of one |
| `exception.values.type` | The kind of failure |
| `exception.values.stacktrace` | Where, when there is a stack |
| `exception.values.stacktrace.frames` | Up to 50 places in orch's own code |
| `exception.values.stacktrace.frames.function` | orch's function |
| `exception.values.stacktrace.frames.filename` | Its file, as a path inside orch's repository; in the app's window, one of its built scripts |
| `exception.values.stacktrace.frames.lineno` | Line |
| `exception.values.stacktrace.frames.colno` | Column, in the app's window only |
| `fingerprint` | A hash that puts the same failure together |

The request also carries the collector's key and `orch/<version>` as its user
agent. It follows no redirect. A report in which orch's redaction of secrets
finds anything is dropped whole.

### The words a report can hold

| Field | All its values |
|---|---|
| `tags.component` | `cli`, `server`, `dashboard`, `app`, `window`, `other` |
| `exception.values.type` | `panic`, `nil_dereference`, `index_out_of_range`, `slice_out_of_range`, `nil_map_write`, `concurrent_map_access`, `type_assertion`, `divide_by_zero`, `stack_overflow`, `out_of_memory`, `deadlock`, `unexpected_signal`, `js_error`, `js_type_error`, `js_reference_error`, `js_range_error`, `js_syntax_error`, `js_unhandled_rejection`, `js_render_error`, `start_failed`, `update_check`, `update_download`, `update_verify`, `update_install`, `update_replace`, `other` |
| `tags.code` | `config`, `tasks`, `missing_agent`, `git`, `database`, `sandbox`, `disk`, `checksum`, `team`, `signature`, `gatekeeper`, `version`, `self_check`, `other` |
| `tags.os` | `darwin`, `linux`, `windows`, `other` |
| `tags.arch` | `amd64`, `arm64`, `other` |

## Servers

orch on your servers follows your choice while the app is connected to them. If
any connected computer, or the server itself, says no, nothing is sent from
there.

- The app tells the server's orch over the ssh connection it already has: as
  it connects, before anything else, at once when you change the setting in the app, and within about
  15 seconds after a change made in a terminal. It writes no file on the server,
  and the server's orch keeps the answer in memory only.
- A server's daemon of another version than the app is told a **no** too, when
  the app connects, even if you decline to replace it. It takes no yes from
  another version, and a change made while the app stays unconnected reaches it
  at the next connect.
- The app says **yes** only when you were shown the notice on that computer and
  left error reports on; **no** when you turned them off, `DO_NOT_TRACK` is set
  there or the file cannot be read; and nothing otherwise.
- The server's own file and environment apply first: no computer can turn
  reporting on where the server says off. A yes does stand for the notice not
  shown on the server. A server where you saw the notice in a terminal and left
  it on reports with no app connected.
- A yes lasts as long as the connection that said it: it ends when that closes
  or goes quiet, as a sleeping computer's does. A no lasts until the same
  computer says yes, or the server's daemon exits.
- A no deletes the reports waiting on the server and its crash files. So does
  the end of the last yes, unless the server's own file shows the notice.
- A new daemon has heard nothing: it goes by the server's file until a computer
  answers. When that file already allows reports, it sends at once. Otherwise it
  keeps what was waiting for that first answer. A crash of the server's daemon
  that waited too long is deleted, whatever the answer.
- The daemon sends what waits at each answer and about every 15 seconds while a
  yes is held, within the [limits](#limits).
- `orch run` and the other orch processes on the server ask its daemon as they
  start, when an error happens and again just before a report is written. A daemon that does not answer in time is no
  permission. With no daemon running, or one from before this, they go by the
  server's file.
- `DO_NOT_TRACK` on a server counts as the daemon's environment has it, and a
  daemon started over ssh may not have what your shell's profile sets. The sure
  way to stop a server is `orch telemetry off` there.
- A program running as your user on the server can edit your choice there, the
  off included. Through the daemon, no computer or program can override the
  server's own off.

An app or a server from before this sends and receives nothing of it.

## Files on disk

| Path | What |
|---|---|
| `~/.orch/telemetry.json` | Your choice |
| `~/.orch/install_id` | The install number: 16 random bytes, not derived from your machine. Made when something is first about to be sent, or by `reset` |
| `~/.orch/telemetry/queue/` | Reports waiting, one a file. Each also notes the project folders it happened in, to ask them again before sending; those are never sent |
| `~/.orch/telemetry/last.envelope` | The last report sent |
| `~/.orch/telemetry/crash/` | A file per running orch, only while a report could leave, where the Go runtime writes a crash. It can hold paths and the panic's message. It is never sent: the next command turns it into a report and deletes it |
| `~/.orch/telemetry/state.json`, `lock`, `send.lock` | What the limits need |
| `~/.orch/telemetry-notice` | That you were told where the usage ping is turned on now |
| `<project>/.orchestrator/state/onboarding.json` | Which [milestones](#onboarding-milestones-378) went out |

`telemetry.json` holds:

| Field | What it is | Written by |
|---|---|---|
| `version` | The file's format, `1` | orch |
| `enabled` | `false` turns everything off. Absent, error reports count as on; it never turns the usage ping on | `orch telemetry on` / `off`, or the app |
| `noticeVersion`, `noticeShownAt` | Which notice you were shown, and when | orch, when it shows the notice in a terminal or you close the app's card |
| `endpoint` | Your own collector of error reports, as a DSN (`https://key@host/project-number`). Anything else is refused, and `orch telemetry status` and `orch doctor` say so | you |
| `usage`, `usageEndpoint` | Turn the usage ping on, and where it goes | you |

orch reads the file only when it is yours and nobody else can write it (nor
`~/.orch`) and it is not inside the project you are in (a `HOME` set to a
repository; your own home folder never counts as one); otherwise nothing is sent, and `orch doctor` says why. A
`~/.orch/telemetry` that is a link is not used. What orch
writes is mode `0600`, and fields it does not know are kept.

## Limits

| Limit | Value |
|---|---|
| Reports waiting to be sent | 20 |
| New reports in a day | 20 |
| The same error | once every 24 hours |
| A report that could not be sent is dropped after | 7 days |
| ... or after this many failed answers (408, 429, 5xx) | 5 |
| A report the collector refuses (any other 4xx) is deleted after | 1 answer |
| Least time between two sends from one computer | 1 hour |
| A send takes at most | 2 s |
| Places in orch's code per report | 50 |
| Errors the app's window reports in a minute, at most | 5 |
| The app's first send after it starts | 1 min |
| ... and then it tries again every | 15 min |
| On a server, a command's question to the daemon as it starts | 0.1 s |
| ... and when an error happens | 0.5 s |
| A yes from a computer that went quiet ends after | 15 s |
| A crash of a server's daemon waits for an answer at most | 24 hours |

A failed send never shows an error and never changes an exit code.

## Other network calls

orch reads public release information from GitHub and npm at most once a day,
to tell you an update is out. `ORCH_NO_UPDATE_CHECK=1` turns that off.

### Calls orch makes on its own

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

### Calls you ask for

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

## The usage ping

A separate thing from error reports: which command ran, how long it took and whether it
worked. It is off unless you write both of these in `~/.orch/telemetry.json`
yourself; no command and no screen does it, and no address is built in.

```json
{
  "usage": true,
  "usageEndpoint": "https://your-collector.example/collect"
}
```

It stops with `orch telemetry off`, `DO_NOT_TRACK`, or a project's
`telemetry.enabled: false`. The conditions of [error reports](#when) do not
apply to it: once on, it is sent after every command, also in CI and inside what
orch starts. A project whose `config.yaml` still has `enabled: true` is told
once, at a terminal, where the ping is turned on now, unless you have already
chosen.

### Exactly what one usage event carries

One JSON object, sent once per `orch` invocation, to your `usageEndpoint`, as soon as
the command finishes:

| Field | Type | What it is |
|---|---|---|
| `install_id` | string | The [install number](#files-on-disk), the same one error reports carry: it names an installation, never a person or a project. |
| `version` | string | The `orch` binary's own version (`orch --version`). |
| `os` | string | `runtime.GOOS`, e.g. `linux`, `darwin`. |
| `arch` | string | `runtime.GOARCH`, e.g. `amd64`, `arm64`. |
| `command` | string | Which subcommand ran, e.g. `status`, `run`, `dashboard token rotate`. Never its arguments or flag values. |
| `duration_ms` | integer | How long the invocation took, in milliseconds. |
| `success` | boolean | Whether it exited 0. |

**That is the whole list.** No path, project id or name, nothing from
`tasks.json`, no prompt, output or log line, and no argument or flag value. The
collector sees your IP address.

### Onboarding milestones (#378)

Besides the per-command event, three **milestones** say how far a project got
from `orch init` to an agent finishing a task. Each is sent **at most once per
project**, with the usage ping on, and only once the collector accepts it (a 2xx);
one reached while the ping was off or the collector down goes out on a later
command. `.orchestrator/state/onboarding.json` records which went out, and the
template `orch init` scaffolded.

| `event` | Sent when | Extra field |
|---|---|---|
| `project_init` | the project exists | `template`: the template name, `blank`, or `unknown` for a project initialized before orch recorded it |
| `first_dispatch` | the project's first task went to an agent | `backend`: the backend's name, e.g. `claude` |
| `first_task_done` | an agent first finished a task successfully | none |

A milestone carries `install_id`, `version`, `os`, `arch`, `event` and, where
the table says so, `backend` or `template`. Nothing else.

`orch doctor` shows the same progress as `onboarding.progress`, from the same
local state, whether the ping is on or not.

A failed send never shows an error and never changes an exit code.
