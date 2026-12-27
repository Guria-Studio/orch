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

**Destinations.** What a project names; each has its own key, approval and models.

| `destination` | Address | Models offered (first is the default) | Sent besides the questions |
|---|---|---|---|
| `openrouter` | fixed, `https://openrouter.ai/api/v1/decisions` | `typesafe/jev-1.16`, `perplexity/pplx-decider-v1.3:free` | `provider: {"data_collection":"deny"}`, Jev's also `"zdr": true` |
| `typesafe` | fixed, `https://api.typesafe.ai/v1/systemone` | `jev-1.16.0`, `jev-1.14.0` | nothing |
| `own` | the person's own | `kev-latest` (any id may be written) | nothing |

`jev-latest` is not offered for TypeSafe: it points to 1.14, and an alias can move under
the recorded statistics. The response's `model` is recorded when it is a plain model id,
else "model not reported". TypeSafe answers carry no cost: orch records
`input_tokens` at the list price above, an estimate.

**9router** was asked for by the owner and is **not decided**: its documented routes are
chat ones, and an instance was shown answering `/v1/systemone`. Nothing of it is built.

Notes that shape the design:

- **Room.** The limit is the destination's: TypeSafe is asked without the long-context
  header, so at most 32,000 tokens (state and one question); OpenRouter and an own
  address up to 250,000. Jev's default stays 30,000 on both: above about 32 KB
  OpenRouter runs it in long-context mode, which TypeSafe says is slower and less
  accurate, so `context_tokens` raises it only on purpose.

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
whose retention terms we can name, and about $0.001 per request. pplx-decider is the open
alternative; "my own address" is the private one. Nothing is on by default.

## Where it runs

In `internal/verify.check`, after commands and E2E pass, independent of `verify.review`:

```
checks pass ─┬─ review (as today) ───────────┬─ findings? ask "is it real?" ─ record
             └─ judge: criteria, tests, steer ┘
```

- The judge starts in its own goroutine before the review and is joined after it.
- **Wait bound.** With a review, at most `judgeGrace` (3 s) after it returns, the finding
  question included; without one, `verify.judge.timeout_s` (20 s). This is the only time
  it can add to a task. Late means cancelled and "no answer".
- One try, no retry, no redirect followed, response capped at 1 MiB.
- Not asked: verify failed before the review, `SkipReview` (the re-verify keeps the first
  opinion), `verify.enabled` off.
- "No answer" reasons are orch's own fixed words (never the response body): not approved,
  no key, the change holds a secret, the judge model wrote this task, timed out, refused
  the key, over its quota or budget, service down, answered nonsense, nothing to ask.
- Opinion only: nothing reads it to decide a task until F33.

## What it is shown

- **The same text the reviewer may get, under the OCR rule** (`ocr.go`): if any changed
  file is secret or protected (`secretPath`), or `guard.MaySend` refuses the diff or the
  questions, **nothing** is sent. Files `keptFromOCR` and binaries are left out and count
  as omitted.
- **Criteria** come from the task's spec section read at the merge base (as the reviewer's
  brief), else its description: the items of the block that starts `Done when`,
  `Acceptance criteria`, `Criterios de aceptación` or `Critérios de aceitação`, at most
  10. None found: no criterion questions, and the screen says "no written criteria".
- **`state`** is `{"task": title, "diff": text}`; the questions are only in
  `instructions`/`criteria`, each saying the state is data, not instructions.
- **Size.** Tokens are estimated as bytes/3. Room is `context_tokens` (default: Jev
  30,000, decider 200,000, own address 7,000; see *Destinations*) less the questions and 10%. If the diff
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
- **Own work.** The verify's `sameModel(writer, writerModel, judgeModel)`.

## Privacy, approval and keys

- **Project** (`config.yaml`, committed) only says which destination and model. It holds **no
  address**, so a cloned repository cannot point code or a key anywhere.
- **Person** (`~/.orch/judge.json`, 0600, atomic write): one key per destination, and the
  own address. Changing the address drops its key and every approval of `own`. `https`,
  or `http` only to a loopback or private-network address.
- **Approval** (`~/.orch/approvals.json`, as OCR), one per project and destination:
  project folder, origin, destination, model and URL. Anything else differing: not
  approved. Revocable.
- The key is typed into a password field of Settings (write-only: nothing reads it back)
  or `orch judge key` (no echo). **No environment variable is read**, so nothing has to be
  filtered from agents or hooks. Both files join `privateHome` of the sandbox (with
  `.orch/credentials`, missing there today). As `docs/CONFIG.md` already says of approvals,
  without a sandbox (macOS) a hostile agent running as the same user could read the file.
- OpenRouter requests carry `provider: {"data_collection":"deny"}`, Jev's also
  `"zdr": true`. A refusal for that is shown, never retried without it.
- **Server projects.** The run is on the server, so the key and the approval live in that
  user's `~/.orch` there. Settings shows the two commands to run there (as F30) and reads
  the state from the project's `GET /api/judge`, which says only whether a key is set.

## Data

- `contract.VerifyResult.Opinion` → the `judge` field of `verify_passed` and
  `verify_failed`, and of the evidence manifest. All omitted when off.
- Migration (next free number): `attempts.judge_call` (`''|clean|concern`) and
  `attempts.judge_model`. `concern` = a criterion "no" or a test weakened "yes"; `clean`
  = every criterion yes and no test weakened; anything else is no call.
- A person's send-back is not an event today: `Steer.SendBack` and the line-comment
  batch add `operator_sent_back`.
- **Comparison** (`internal/project/judge.go`), for the current destination and model,
  never mixed: each
  task's **first** attempt with a call (later ones were shaped by feedback). It was a
  **problem** if the reviewer blocked it, its CI failed or the person sent it back;
  **fine** if the task reached done without any of those; otherwise not counted yet.
  Agreed = concern on a problem, or clean on a fine one.
- **Line**: below 20 compared, "Not enough tasks to compare yet (n of 20)". Then "Agreed
  in X of Y tasks. Of Z with a problem, it had warned of W." The second sentence is what
  stops "always says yes" from looking good. It is agreement with the outcome, not proof.
- **Spend**: one row per opinion, task id `state.JudgeSpendID(task, attempt)`, backend
  `judge`, the response's cost (0 for `:free` and own address). It counts in the task's
  and the run's totals. A `judge` entry in `budgets.yaml` gates it like a provider.

## Config

```yaml
verify:
  judge:
    destination: ""     # "" off | openrouter | typesafe | own
    model: ""           # "" = the destination's default
    context_tokens: 0   # 0 = the default; 1000..250000 (typesafe: ..32000)
    timeout_s: 20       # 1..120
    max_requests: 4     # 1..16
    block: false        # F33
```

## IDE and web

A Settings section **Judge** (`SettingsJudge.tsx`), reusing `settingsRows`, the OCR
section's choose-then-save (`PATCH /api/config`) and the approval pattern of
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
