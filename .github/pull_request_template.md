<!--
Target branch: `develop`. `main` only receives release PRs from `develop`.
Title: conventional commits (feat: / fix: / test: / docs: / chore: / refactor:).
-->

## What and why

<!-- What this changes and the problem it solves. `Closes #N` if there is an issue. -->

## How it was tested

<!-- Commands you ran and what they showed. A new test should be seen failing
     against the bug before the fix (CONTRIBUTING.md). If a user sees the change
     (an error, a prompt, a screen), paste or screenshot it. -->

## Checklist

- [ ] The PR targets `develop`.
- [ ] `make test` and `make lint` pass (or the failures are the known ones in CONTRIBUTING.md).
- [ ] Tests cover the change.
- [ ] Docs follow the code: a new command, flag or config key has its row in `docs/CLI.md` / `docs/CONFIG.md`.
- [ ] No secrets, tokens, personal paths or other private data in the diff, test fixtures or screenshots.
- [ ] No new third-party dependency, or the PR says which one and why.
