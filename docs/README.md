# orch documentation

The docs in this folder describe orch as it works today. Planning history
(brainstorms, sprint plans, the old launch plan) lives in
[`history/`](history/README.md) and is not current behaviour.

## Using orch

| Doc | What it covers |
|---|---|
| [`MANUAL.en.md`](MANUAL.en.md) · [`es`](MANUAL.es.md) · [`pt`](MANUAL.pt.md) | The manual: install, create a project, plan, run, the dashboard, the client page, the router, budgets, MCP, troubleshooting. |
| [`OPEN-MODELS.en.md`](OPEN-MODELS.en.md) · [`es`](OPEN-MODELS.es.md) · [`pt`](OPEN-MODELS.pt.md) | Letting a cheaper, open model do the small tasks: the three recipes, OpenRouter, your own server, the reviewer. |
| [`CLI.md`](CLI.md) | Every command and flag, one row each. |
| [`CONFIG.md`](CONFIG.md) | Every `config.yaml` key and environment variable. |
| [`SPEC-FORMAT.md`](SPEC-FORMAT.md) | The spec markdown `orch atomize` turns into `tasks.json`. |
| [`SPEC-IMPORT.md`](SPEC-IMPORT.md) | Running spec-kit and OpenSpec plans with orch. |
| [`PREFLIGHT.md`](PREFLIGHT.md) | `orch doctor`, `orch validate` and the init wizard. |
| [`OBSERVABILITY.md`](OBSERVABILITY.md) | The read-only commands for watching a run from the terminal. |
| [`MCP.md`](MCP.md) | `orch mcp`, the MCP server agents use to read and report state. |
| [`BENCH.md`](BENCH.md) | `orch bench`: the same project run with each provider, compared. |
| [`DOGFOODING.md`](DOGFOODING.md) | How agents report problems with orch, and the review queue before anything is sent. |
| [`TELEMETRY.md`](TELEMETRY.md) | Every network call orch makes, how to turn each off: error reports, the usage ping and the rest. |

## The dashboard and the client page

| Doc | What it covers |
|---|---|
| [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md) | The dashboard's profiles and how to give it a public URL. |
| [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md) | From a new project to a live page your client opens. |
| [`CLOUD.md`](CLOUD.md) | `orch publish --to cloud`: the client page on a Worker in your own Cloudflare account. |
| [`SNAPSHOT-SCHEMA.md`](SNAPSHOT-SCHEMA.md) | The JSON the client page is built from. |
| [`UI-CHECKS.md`](UI-CHECKS.md) | Checking the dashboard in a real browser. |

## Desktop app

The desktop app's guide is [`desktop/README.md`](../desktop/README.md). The
product and architecture docs for its work in progress are in
[`prd/`](prd/) and [`arch/`](arch/) (written with orch's own planning
pipeline; `arch/000-discovery.md` maps the codebase).

## Working on orch

| Doc | What it covers |
|---|---|
| [`../CONTRIBUTING.md`](../CONTRIBUTING.md) | How to build, test and send a change. |
| [`CI-REVIEW.md`](CI-REVIEW.md) | CI, the Gemini review, branch protection, auto-merge and fork PRs. |
| [`RELEASING.md`](RELEASING.md) | Cutting a release. |
| [`architecture/`](architecture/README.md) | Diagrams of the Go binary and the facts they are drawn from. |
| [`media/`](media/) | The demo GIF, its script and notes on what it shows. |
