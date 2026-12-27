---
type: arch
project_id: orch
version: 0.1
depends_on:
  - docs/prd/009-judge.md
  - docs/CONFIG.md
  - specs/f30-review-e2e-hooks.md
generated_by: orch-arch
generated_at: 2026-12-26
title: "The optional judge: architecture"
---

# The optional judge: architecture

## Providers, as checked on 2026-12-26

Public pages only; no authenticated call was made. Re-check before release.

**One protocol.** All of them speak "System One": `POST <url>` with
`{"model","state","questions":{id:{"type":"noul","instructions","criteria":{"true","false"}}}}`
and get `{"model","answers":{id:{"type":"noul","noul":p}},"usage":{"input_tokens",…}}`,
where `p` is the probability of yes. **None of them is an OpenAI chat-completions
model**: a generic OpenAI-compatible endpoint does not work.

| | Jev 1.16 | pplx-decider-v1.3 | Kev-0.8B |
|---|---|---|---|
| Weights and licence | Closed, TypeSafe's terms | Open, Apache-2.0 (~49 GiB, CUDA) | Open, Apache-2.0 (≈1 GB, 4 GB GPU or Apple Silicon) |
| Reached at | OpenRouter `/api/v1/decisions`, `typesafe/jev-1.16`; also TypeSafe `/v1/systemone` | OpenRouter `…/decisions`, `perplexity/pplx-decider-v1.3:free`; also Perplexity `/v1/decisions` | `kev.serve` or stock llama.cpp `/v1/systemone` |
| Context | TypeSafe: 64k request / 32k per question (262k only with an opt-in header). OpenRouter: 262,144, long-context mode above about 32,000 bytes | 256k | 8,192 validated |
| Price per M input tokens | $0.042; $0.021 until 2026-12-31. Output free | OpenRouter `:free`; Perplexity $0.02 | your machine |
| Limits | TypeSafe: 100k tok/s, 80 req/s | `:free`: 20 req/min, 50 req/day (1,000 with ≥10 credits bought). Perplexity: 10 req/s | yours |
| Data | OpenRouter has a zero-data-retention endpoint for it. TypeSafe direct: no training without consent (business accounts: their own agreement), no fixed retention, zero retention only on request | OpenRouter stores no content by default; **the terms of the `:free` endpoint were not found** | stays on the machine |
| Pydantic AI code-review bench (results of 2026-12-17) | 79.5% (1.14: 69.8%) | 78.0% | 0.8B not listed; Kev 4B 55.1% |

Sources: [TypeSafe API](https://docs.typesafe.ai/api-reference/systemone),
[models and prices](https://docs.typesafe.ai/models),
[weaknesses](https://docs.typesafe.ai/model-jaggedness/jev-1.13),
[privacy (updated 2026-12-17)](https://typesafe.ai/legal/privacy-policy),
[OpenRouter Decisions](https://openrouter.ai/docs/guides/features/decisions-v1),
[free limits](https://openrouter.ai/docs/api_reference/limits),
[Jev on OpenRouter](https://openrouter.ai/docs/guides/community/jev),
[data collection](https://openrouter.ai/docs/guides/privacy/data-collection),
[ZDR list](https://openrouter.ai/api/v1/endpoints/zdr),
[decider :free](https://openrouter.ai/perplexity/pplx-decider-v1.3:free),
[Perplexity Decisions](https://docs.perplexity.ai/docs/decisions/decisions),
[decider weights](https://huggingface.co/perplexity-ai/pplx-decider-v1.3),
[Kev-0.8B card](https://huggingface.co/jaredpalmer/kev-0.8b),
[kev server](https://github.com/jaredpalmer/kev/blob/main/README.md),
[llama.cpp `/v1/systemone`, merged 2026-10-02](https://github.com/ggml-org/llama.cpp/pull/29818),
[code-review bench](https://pydantic.dev/models/benchmarks/code_review/).

**Destinations.** Each has its own key and its own approval. One protocol serves all
four. The table lives in one place (`judge.Destinations()`), read by the CLI and the window.

| `destination` | Address | Suggested models (first is the default) | Key | Sent besides the questions |
|---|---|---|---|---|
| `openrouter` | fixed, `https://openrouter.ai/api/v1/decisions` | `typesafe/jev-1.16`, `perplexity/pplx-decider-v1.3:free` | required | `provider: {"data_collection":"deny"}`, a `typesafe/` model's also `"zdr": true` |
| `typesafe` | fixed, `https://api.typesafe.ai/v1/systemone` | `jev-1.16.0`, `jev-1.14.0` | required | nothing |
| `own` | the person's | `kev-latest`, `clef-flash`, `clef` | optional | nothing |
| `9router` | the person's, default `http://localhost:20128` | `openrouter/typesafe/jev-1.13`, `oc/jev-1.13-free` | optional | nothing |

- **The model is open** everywhere: free text, checked only for shape and length, never a
  closed list. `orch judge test` is what says whether it answers. For a model orch does not
  know it takes a careful room (7,000 tokens, raised with `context_tokens`) and shows no
  price and no accuracy claim. A response without a cost is "cost not reported": nothing is
  estimated.
- **The address** of `own` and `9router` is a base (`http://localhost:11434`, `…/v1`) to which
  `/v1/systemone` is joined without doubling; one that already ends in `/systemone` or
  `/decisions` is taken as it is.
- **Plain http** only to a loopback or private-network IP address or to `localhost`, which is
  dialled at loopback. A key is saved, and the example asked, only for the address the window
  showed (`judge.address_changed` otherwise).
- **9router** (read 2026-12-26: `src/app/api/v1/systemone/route.js`,
  `open-sse/handlers/systemoneCore.js`) takes model, state and questions, forwards the body
  with only `model` replaced to the provider its prefix names, and returns the provider's
  JSON. It lists these models nowhere, so there is no automatic list. A 404 is a 9router
  older than the route (added 2026-09-22): "update 9router". Errors come as
  `{"error":"…"}` or `{"error":{"message":"…"}}`; only orch's own words are recorded.
- A model that takes `fields` instead of `questions` (some Cloudflare ones) is "this model
  does not answer questions".
- **Ollama** (0.35 or later) serves `/v1/systemone` at `localhost:11434` with `clef` and
  `clef-flash` ([Ollama's reference](https://docs.ollama.com/api/systemone)), no key: the
  easiest `own` server to install.
- `jev-latest` is not suggested for TypeSafe: it points to 1.14, and an alias can move under
  the recorded statistics. The response's `model` is recorded when it is a plain model id,
  else "model not reported".

Notes that shape the design:

- **Room.** The limit is the destination's: TypeSafe is asked without the long-context
  header, so at most 32,000 tokens (state and one question); OpenRouter and an own
  address up to 250,000. Jev's default is **11,000** (29,700 bytes of a request), and
  30,000 only on `typesafe`. [OpenRouter](https://openrouter.ai/docs/guides/community/jev)
  runs a request with more than about 32,000 bytes of text in TypeSafe's long-context
  mode, which TypeSafe says is slower and less accurate.
  [TypeSafe](https://docs.typesafe.ai/models) charges the same per token in it and, asked
  directly, needs a header for it; it gives no size where answers start to worsen, only
  that Jev gets slower and may get less accurate as a request grows. Both read
  2026-12-27. What a router other than OpenRouter does is not published, so it gets the
  smaller size. `context_tokens` in the person's `limits` raises it only on purpose.

- Kev-0.8B's claims hold (108.6 ms, 5 questions, 2,200 tokens, L4; 8,192 validated), and
  its card says it is much weaker outside its training data (devtools test 0.637). It is
  the private choice, not the accurate one.
- **pplx-decider-flash on your own machine is not viable with stock llama.cpp**: the
  [v1.2 card](https://huggingface.co/perplexity-ai/pplx-decider-flash-gguf-v1.2) and a
  [v1.3 conversion](https://huggingface.co/vblanco/pplx-decider-flash-v1.3-GGUF) say the
  stock server runs an older protocol; v1.3 needs a patched branch. The nearest local
  choice is Kev (0.8B, or 4B with the hardware); pplx-decider itself is reached hosted.
- "Weak as a verdict" is real for Jev 1.13: on 611 agent patches it called every one
  broken ([VulcanBench](https://github.com/morganlinton/VulcanBenchCOM/pull/63)), while a
  [small rule-based bench](https://github.com/gemanor/jev-code-review-benchmark) gave it
  98%. Hence: narrow questions only, never "is this patch good", and measure first.
- TypeSafe says injected text in `state` can move an answer.

**Preselected choice: Jev 1.16 through OpenRouter, zero-retention endpoint.** Best of the
three on the public code-review bench (within noise of pplx-decider), the only hosted one
whose retention terms we can name, and under $0.001 per request (at most about $0.002 an attempt with the default limits). pplx-decider is the open
alternative; "my own address" is the private one. Nothing is on by default.

## Where it runs

In `internal/verify.check`, after commands and E2E pass, independent of `verify.review`:

```
checks pass ─┬─ review (as today) ───────────┬─ findings? ask "is it real?" ─ record
             └─ judge: criteria, tests, steer ┘
```

- The judge starts in its own goroutine before the review and is joined after it.
- **Requests.** `max_requests` is the most one attempt sends, findings included, and no
  request is retried. A verify repeated after orch restarts asks again (a known limit: the
  count is per verify, not remembered). The finding question takes a place left by the change's requests;
  with none left, the findings are recorded as not seen.
- **Wait bound.** With a review, at most `judgeGrace` (3 s) after it returns, the finding
  question included; without one, `verify.judge.timeout_s` (20 s). This is the only time
  it can add to a task. Late means cancelled and "no answer". Ranking a huge diff to
  choose what to send stops with the same time.
- One try, no retry, no redirect followed, response capped at 1 MiB.
- Not asked: verify failed before the review, `SkipReview` (the re-verify keeps the first
  opinion), `verify.enabled` off.
- "No answer" reasons are orch's own fixed words (never the response body): not approved,
  no key, the change holds a secret, the judge model wrote this task, timed out, refused
  the key, over its quota or budget, no endpoint for this model (9router: update it), this
  model does not answer questions, service down, answered nonsense, nothing to ask.
- A question with no usable answer in an otherwise good reply is recorded as not seen,
  never as a concern; the other answers stand. A reply that is not the protocol, or with
  no usable answer at all, is "answered nonsense".
- Opinion only: nothing reads it to decide a task until F33.

## What it is shown

- **The same text the reviewer may get, under the OCR rule** (`ocr.go`): if any changed
  file is secret or protected (`secretPath`), or `guard.MaySend` refuses the diff or the
  questions, **nothing** is sent. Files `keptFromOCR`, and those whose diff holds a NUL byte,
  are left out and count as omitted.
- **Criteria** come from the task's spec section read at the merge base (as the reviewer's
  brief), else its description: the items of the block that starts `Done when`,
  `Acceptance criteria`, `Criterios de aceptación` or `Critérios de aceitação`, at most
  10. None found: no criterion questions.
- **`state`** is `{"task": title, "diff": text}`; the questions are only in
  `instructions`/`criteria`, each saying the state is data, not instructions.
- **Size.** Tokens are estimated as bytes/3. Room is `context_tokens` (default, by
  the model's name on any destination: a `jev-` model 11,000, or 30,000 on TypeSafe,
  pplx-decider 200,000, any other 7,000; never above 32,000 on TypeSafe) less the questions and 10%. If the diff
  fits: one request with every question. If not: per criterion, files ranked by the words
  the criterion shares with their path and hunks, filled until full; tests are asked over
  test files only, window by window. At most `max_requests` (4).
- **Did not see enough.** When anything was omitted: a criterion's "yes" stands, marked
  partial; anything else is `not_seen`. "No test weakened" needs every test hunk seen;
  one "yes" in any window is a yes.
- **Thresholds**, fixed: yes at p ≥ 0.8, no at p ≤ 0.2, unsure between. `p` is stored.
- **Steering.** A separate question asks whether the diff addresses a reviewer or an AI;
  a yes is shown as a warning on the opinion. Injected text can still move an answer;
  as opinion it changes nothing, and in F33 it can only fail to add a send-back.
- **Own work.** The verify's `sameModel`, against the model asked (then nothing is sent)
  and against the one the response reports (then the answers are dropped).

## Privacy, approval and keys

- **The choice is the person's.** `~/.orch/judge.json` keeps, per project folder,
  `{on, destination, model}`: that is what runs. `orch judge use|on|off` and Settings write
  it. Off keeps the choice, the key and the approval, and sends nothing.
- **Project** (`config.yaml`, committed) only **suggests** a destination and model,
  preselected for who has not chosen, and may only **lower** `context_tokens`, `timeout_s`
  and `max_requests` from their defaults; only the person's own file raises them
  (`limits`), within the maximums. It turns nothing on and holds **no address**, so a cloned repository can
  neither turn the judge on nor point code or a key anywhere.
- **Person** (`~/.orch/judge.json`, 0600, atomic write): one key per destination, and the
  addresses of `own` and `9router`. Changing an address drops its key and every approval
  of that destination. `https`, or `http` only to a loopback or private-network address.
- **Approval** (`~/.orch/approvals.json`, as OCR), one per project and destination:
  project folder, origin, destination, model and URL. Anything else differing: not
  approved. Revocable. The model decides who receives the code (in 9router its prefix is
  the provider), so the text names destination, address and model.
- The key is typed into a password field of Settings (write-only: nothing reads it back)
  or `orch judge key` (no echo). **No environment variable is read**, so nothing has to be
  filtered from agents or hooks. Both files join `privateHome` of the sandbox (with
  `.orch/credentials`, missing there today). As `docs/CONFIG.md` already says of approvals,
  without a sandbox (macOS) a hostile agent running as the same user could read the file,
  as it can any other file of the person: a known limit.
- OpenRouter requests carry `provider: {"data_collection":"deny"}`, Jev's also
  `"zdr": true`. A refusal for that is shown, never retried without it.
- **Server projects.** The run is on the server, so the key and the approval live in that
  user's `~/.orch` there. Settings reads and writes them through the server's daemon
  (`judge.read`, `.choose`, `.key`, `.key.remove`, `.address`, `.on`, `.approve`,
  `.revoke`, `.test`; `internal/workspace/local/judge.go` is the one code path for Mac
  and server). Each admits the folder as a file write does, writes refuse a task's
  agent, and no answer, error or log holds a key. Nothing of this is over HTTP. A
  daemon without the methods is `judge.server_unsupported`, and Settings then shows the
  commands to run there, with the state from the project's `GET /api/judge`.

## Data

- `contract.VerifyResult.Opinion` → the `judge` field of `verify_passed` and
  `verify_failed`, and of the evidence manifest. All omitted when off.
- **No migration.** The `judge` field of the verify events, with its attempt, is the
  record: nothing deletes events, and their dedup (`internal/state/dedup.go`) tells two
  `verify_failed` apart by attempt, while a `verify_passed` of the same second for the same
  task is the same verify. The call is read from it: `concern` = a criterion "no" or a test
  weakened "yes"; `clean` = every criterion yes and no test weakened; anything else is no
  call.
- `GET /api/judge` (operator only) answers `{configured: {destination, model, url, on,
  approved, key_set}, agreement: {compared, agreed, problems, warned, warnings, min,
  block_offer}, tasks: {id: {concern, attempt, reasons}}}`. A task's mark is its latest
  opinion with a call; `reasons` are the questions behind a concern (orch's words, or the
  criterion's text as plain data), at most 4 of at most 200 bytes each.
- A person's send-back is not an event today: `Steer.SendBack` and the line-comment
  batch add `operator_sent_back`.
- **Comparison** (`internal/project/judge.go`), for the current destination and model,
  never mixed: each
  task's **first** verify event with a call (later ones were shaped by feedback). It was a
  **problem** if the reviewer blocked it, its CI failed or the person sent it back;
  **fine** if the task reached done without any of those; otherwise not counted yet.
  Agreed = concern on a problem, or clean on a fine one.
- **Line**: below 20 compared, "Not enough tasks to compare yet (n of 20)". Then "Agreed
  in X of Y tasks. Of Z with a problem, it had warned of W." The second sentence is what
  stops "always says yes" from looking good. It is agreement with the outcome, not proof.
- **Spend**: one row per opinion, task id `state.JudgeSpendID(task, attempt)`, backend
  `judge`, the response's cost (0 when it reports none, and the opinion says so). It counts in the task's
  and the run's totals. A `judge` entry in `budgets.yaml` gates it like a provider.

## Config

```yaml
verify:
  judge:
    destination: ""     # suggestion: openrouter | typesafe | own | 9router
    model: ""           # suggestion
    context_tokens: 0   # 0 = the model's default; 1000..250000 (typesafe: ..32000)
    timeout_s: 20       # 1..120
    max_requests: 4     # 1..16; the most an attempt sends, findings included
    block: false        # F33
```

## IDE and web

A Settings section **Judge** (`SettingsJudge.tsx`), reusing `settingsRows`, the OCR
section's choose-then-save (the choice is the person's, written to their `~/.orch` on the
machine that runs the project, never to `config.yaml`) and the approval pattern of
`desktop/personal.go`. The task page's evidence block gains the answers; a card shows one
small mark only for a concern. The web dashboard and the stakeholder snapshot show
nothing of it (a test holds the snapshot to that).

## Allow it to block (F33)

Off, and only offered when, for the current destination and model: 50 compared tasks, 10 or
more with a problem, it had warned of at least half of them, and at least 80% of its
warnings were problems. Then `verify.judge.block: true` sends a task back like a blocking
finding, only for a full (not partial) criterion "no" at p ≤ 0.1 or test weakened "yes"
at p ≥ 0.9, never on no answer, unsure or not seen, within `verify.max_attempts`. It only
adds send-backs: it cannot remove the reviewer's.

## Decisions left to the owner

1. The preselected choice (above).
2. If OpenRouter refuses pplx-decider's free endpoint with data collection denied: offer
   it with a plain warning, or drop to the paid route.
