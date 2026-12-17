# Security policy

## Supported versions

Only the **latest release** is supported. Fixes land on `develop`, reach
`main`, and ship in the next release; there are no backports to older
versions. `orch upgrade` (or `scripts/install.sh`) moves you to the latest one.

## Reporting a vulnerability

Please report it **privately**, through GitHub's private vulnerability
reporting:

**<https://github.com/Guria-Studio/orch/security/advisories/new>**

Do not open a public issue, pull request or discussion for it. A useful report
says which version (`orch version`), which platform, what an attacker needs
(local access, a crafted `tasks.json`, a malicious repository, network reach
to the dashboard...), and the smallest steps that show it.

## What to expect

orch is a non-commercial project with a single maintainer, so handling is
best effort:

- an acknowledgement, usually within a week;
- a fix, or a reasoned decision not to fix, discussed in the advisory;
- credit in the advisory and the release notes, if you want it.

There is **no bug bounty**.

## Scope

In scope:

- the `orch` CLI and engine (`cmd/orch`, `internal/`), including the dashboard
  it serves and its MCP server;
- the desktop app (`desktop/`);
- the workspace daemon that runs on a server for the desktop
  (`internal/workspace/`);
- the install script (`scripts/install.sh`) and `orch upgrade`.

Out of scope: vulnerabilities in the agent CLIs orch launches (claude, codex,
opencode, gemini, agy, muse, pi) or in their models — report those to their
vendors — and anything that follows from the threat model below working as
described.

## Threat model, in short

orch runs AI coding agents on your machine, unattended. Read this before
pointing it at a repository you do not trust.

- **Agents run as you.** Each task's agent is a child process with your user's
  permissions. It inherits orch's environment (your API keys and tokens
  included), plus the few variables orch adds, and works in the task's git
  worktree. Anything you can do from a shell, an agent can do unless its own
  CLI stops it.
- **Each CLI's own guard is all there is by default.** orch starts every CLI
  in a headless mode that cannot ask you anything:
  - `claude` runs with `--permission-mode acceptEdits`: file edits go through,
    shell commands only when the project's settings allow them
    (`orch claude-permissions` adds the ones orch needs).
  - `codex` runs with `--approve-for-me`, which keeps writes to its
    workspace-write sandbox; orch adds the directory holding the project's
    database with `--add-dir`.
  - `agy` follows the allow-rules in its settings (`orch agy-permissions`).
  - `gemini` runs with `GEMINI_CLI_TRUST_WORKSPACE=true` so it accepts the
    fresh worktree; what it then lets the agent run is its own default.
  - **`opencode` runs with `--auto`**, which approves every permission its
    config does not deny.
  - **`muse` runs with `--approval-mode never --disable-sandbox`**: no
    approvals and no sandbox of its own.
  - **`pi` has no permission system and no sandbox**: its tools run unasked.
- **The orch sandbox is opt-in and Linux only.** `dispatch.sandbox: true`
  confines each agent with Landlock (Linux 5.19+) to its worktree, the
  project's database directory, `/tmp` and its CLI's config, with the system
  read-only and the rest of `$HOME` (SSH keys, other projects) out of reach.
  It restricts the **filesystem only**, not the network. It is **off by
  default**; on macOS and Windows it is not available, and `orch run` refuses
  to start with it on rather than run agents unconfined.
- **Inputs are instructions.** `tasks.json`, specs, issues and the repository
  itself become the agent's prompt. A malicious repository or spec can steer
  an agent; treat them like code you are about to run.
- **The dashboard** binds to `127.0.0.1` by default. Bound beyond localhost,
  every remote request needs its token.
- **The workspace daemon** listens on a Unix socket in the server user's
  home and requires a token; the desktop reaches it over your own SSH.
- **The install script** checks every archive against the release's
  `checksums.txt` and stops when it cannot.
