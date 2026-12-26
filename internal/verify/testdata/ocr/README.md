# Open Code Review captures (F30.1.T1)

Captured 2026-12-26 from `ocr` 1.15.1 (homebrew-core, darwin/arm64) on toy
repositories. **Every model answer here is from a fake OpenAI-compatible server on
127.0.0.1**, not from a model. No key was used and nothing was spent. `ocr` ran in
an empty temporary home, under a macOS sandbox profile that allows only localhost.

So these files show what `ocr` does. They do not show what a model does: token
counts, `elapsed`, findings text and severities are invented by the fake server.

Paths, ids and hashes are replaced (`/toy/repo`, all-zero ids). Unless a row says
otherwise the run is the range mode of the spec:
`ocr review --from main --to work --format json --audience agent --provider <p> --model <m>`.

## Version to require

**1.15.1** or later: everything below was seen only there. The security floor is
1.11.1 (GHSA-wwg6-qfxw-xffj); 1.11.1 to 1.15.0 were not tried. `ocr version`
prints two lines (`version.txt`): `open-code-review 1.15.1 darwin/arm64`, then
the repository URL. Read the second word of the first line.

## The spec's unknowns

| Question | Answer |
|---|---|
| `--provider openrouter` with the environment key alone | **Only if OCR's `config.json` has an entry for the provider**, such as `{"providers":{"openrouter":{}}}`. With no file, or `{}`, it fails before any request (`no-key.stderr.txt`, `key-probe-no-settings-file.stderr.txt`). With the entry and `OPENROUTER_API_KEY`, it connects to `openrouter.ai:443` (seen at a local proxy that refused it). |
| Missing key | Exit 1, **empty stdout**, the reason on stderr (`no-key.json` is empty on purpose). |
| Service down | Exit 1, JSON with `status: "failed"`, `comments: null`, about 15 s and 6 attempts (`unreachable.json`). |
| Exact JSON | `findings.json`, `clean.json`, `skipped.json` and the rest; table below. |
| `ocr version` | See above. |
| Can the tools read untracked files | Not in range mode. In workspace mode they can (`outside-workspace.tools.txt`). |
| Where range mode reads `rule.json` | **From the working tree**, not from the commit. A rule committed and then deleted from the tree is ignored (`repo-rules-commit-only.json`); an uncommitted one applies (`repo-rules.json`). Rule files it references are read from the tree too. |

## What the tools can read (range mode)

The model is offered `file_read`, `file_find`, `code_search`, `file_read_diff`,
`code_comment` and `task_done` (`request-tools.json`). `outside-read.tools.txt`
holds each call the fake server made and what came back.

- **Nothing outside the repository.** `../`, `sub/../../`, absolute paths and
  `/etc/hosts` are refused by git; `file_patterns` with `..` is refused by `ocr`.
- A committed symlink that points outside returns the link's text, not the target.
- Untracked, ignored and `.git/` files do not exist for the tools.
- **Every tracked file is readable**, `.env.production` included, and with
  `side: "old"` also files the change deleted. `code_search` returns their lines.
- `--exclude` limits what is reviewed, **not** what the tools read
  (`exclude-tools.tools.txt`). OCR's secret-path list does not limit them either.

## What the repository's files change

| File | Effect | Removing it in the checkout |
|---|---|---|
| `.opencodereview/rule.json` | Excludes or includes files (`repo-rules*.json`) | Works, no commit needed |
| `.gitattributes` with `-diff` or `binary` | The file is excluded as `binary`; the run stays `complete` (`gitattributes-complete.json`, `preview-binary.json`) | Works, no commit needed (`preview-attributes-removed.json`) |
| root `.gitignore` matching a **tracked** file | Excluded as `gitignore`; **absent from the review's JSON, also from `manifest.coverage.excluded`** (`gitignore-complete.json`); only `--preview` names it (`preview-gitignore.json`) | Does not work: read from the `--to` commit. Committing the removal works (`preview-gitignore-dropped.json`) |
| `.opencodereview/config.json`, `settings.json`, `config.json` | None. Another provider address, `mcp_servers` and their `setup` are ignored (`repo-config.json`) | - |

A `.gitignore` in a subdirectory had no effect.

## The person's own settings

These are in `~/.opencodereview` (or `OCR_HOME`) and apply to orch's runs:

- `providers.openrouter.url` overrides the address, so "openrouter" may not be
  OpenRouter.
- `mcp_servers` are started for the review, with the repository as directory.
- A global `rule.json` can exclude everything (the run is then `skipped`).
- `effort`, `max_tokens` and telemetry settings apply when no flag says otherwise.
- `api_key` or `api_key_cmd` wins over `OPENROUTER_API_KEY`.

## Keys

- `api_key_cmd` is a shell command (`sh -c`) whose one output line is the key. It
  runs once at the start of a review, **not** for `--preview` or `llm providers`,
  with a 60 s limit. Its stderr goes to `ocr`'s stderr. It can keep the key in the
  macOS Keychain, for example
  `ocr config set providers.openrouter.api_key_cmd 'security find-generic-password -s openrouter -w'`
  (the Keychain lookup itself was **not** tried). `config set` creates the
  provider entry and writes `config.json` with mode 0600.
- **Free check that a key is configured**, without reading settings:
  `ocr review --from HEAD --to HEAD --format json --audience agent --provider <p> --model <m>`.
  Exit 0 with `status: "skipped"` when configured (`key-probe-configured.json`),
  exit 1 when not (`key-probe-missing.stderr.txt`). Nothing is sent. It does not
  say the key is valid, it runs `api_key_cmd`, and it writes a session file.
  `ocr llm test` would check validity, with a paid request and no `--provider`.

## `OCR_HOME`

It exists. It replaces the whole `~/.opencodereview`: settings, global rules and
sessions. It must be absolute (a relative one is exit 1).

## Home and network

- A review writes `sessions/<encoded repository path>/<id>.jsonl` (mode 0600) and
  a `.lock`. The `.jsonl` holds the whole conversation: prompts, diff, tool results
  and the directory. Nothing removes it; a temporary checkout gives a new folder
  each time.
- With `OCR_NO_UPDATE=1`, and also without it for `version`, `llm providers`, a
  review and `session list`, no request to another host reached the local proxy.
  The sandbox would have blocked a direct connection silently, so this does not
  prove none is attempted. The provider was the only host asked for.

## Cases

`exit-codes.txt` has every exit code. Exit 0: `complete`, `skipped` and a
`partial` caused **only** by the token budget. Exit 1: `failed`, any other
`partial`, and errors before the review (empty stdout). `status` matched
`manifest.terminal_state` in every run.

| File | Case |
|---|---|
| `findings.json` | One finding of each severity, none, an unknown one, control characters, a file not in the change |
| `clean.json` | No finding |
| `skipped.json`, `skipped-empty-diff.json`, `skipped-unknown-ext.json` | Only a test file; empty range; only an unknown extension |
| `no-key.json`, `unreachable.json` | No settings and no key; closed port |
| `outside-read.json` | The run that asked for the canary |
| `repo-rules*.json`, `repo-config.json` | Repository files, above |
| `comment-bad-arguments.json`, `comment-bad-shape.json` | Failed `code_comment`: `complete`, exit 0, `tool_calls.failure_by_tool.code_comment` |
| `unknown-tool.json` | A tool that does not exist: `complete`, no failure counted |
| `task-failed.json`, `no-tool-call.json` | `task_done` FAILED; text and no tool call |
| `provider-garbage.json`, `provider-no-choices.json`, `http-401.json`, `http-429.json`, `http-500.json` | Provider errors (`retry_report.requests[].attempts[].error_class`) |
| `timeout.json` | `--timeout 1 --effort low` against a server that never answers |
| `cancelled.json` | SIGTERM during a request: JSON is still written |
| `partial-provider.json` | One group of 13 fails: `partial`, exit 1, findings kept |
| `partial-budget.json`, `budget-all.json` | Budget reached with some, and with no, group done |
| `too-large-complete.json` | A large file excluded, run `complete` |
| `preview*.json` | `ocr review --preview --format json`: every changed file, `will_review`, `exclude_reason`. No model, no key, no settings needed |

## Other behaviour a parser meets

- An unknown severity arrives as `low`, an unknown category as `other`; no
  severity stays absent.
- `start_line: 0` means the line could not be placed.
- A finding may name a file outside the change.
- `content` can hold control characters, NUL included.
- `comments` is `null` when a failed run found nothing.
- `--audience agent` also prints the report on stderr when the run fails.
- The default effort reviews twice; `--effort low` once.
- A tiny file was estimated at about 22,000 tokens, so a smaller
  `--max-tokens-budget` reviews nothing.
- A custom provider with a `models` list refuses another `--model`; a preset such
  as `openrouter` only warns.

## Processes

SIGTERM during a request: exit 1 at once, no process left. **SIGTERM to `ocr`
alone while `api_key_cmd` runs is ignored** (still alive after 20 s, with its
`sh` and child). SIGTERM to the process group ends them.

## Still to capture with a real key

A real answer through `openrouter` with the chosen model: that it calls the tools,
sets `severity`, what `summary` counts, and whether the second round repeats
findings. A rejected key against OpenRouter itself. The Keychain `api_key_cmd`
under orch's reduced environment.
