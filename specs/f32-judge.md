---
type: spec
project_id: orch
phase: 32
version: 0.1
depends_on:
  - docs/prd/009-judge.md
  - docs/arch/009-judge.md
  - docs/CONFIG.md
  - docs/CLI.md
  - specs/f30-review-e2e-hooks.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: The optional judge
---

# F32 — The optional judge

A small decision model answers closed questions about a task's finished change. Opinion
only, off by default. `docs/arch/009-judge.md` is the contract: read the section a task
names before writing code.

## Words on screen

The Settings section says exactly this.

| Key | en | es | pt |
|---|---|---|---|
| `judge.what` | A small, fast model answers yes or no questions about each finished task. It is a second opinion: it blocks nothing. Off by default. | Un modelo pequeño y rápido contesta preguntas de sí o no sobre cada tarea terminada. Es una segunda opinión: no bloquea nada. Viene apagado. | Um modelo pequeno e rápido responde perguntas de sim ou não sobre cada tarefa concluída. É uma segunda opinião: não bloqueia nada. Vem desligado. |
| `judge.good_1` | Tells you, criterion by criterion, whether the change shows it was met, so you know where to look first. | Te dice, criterio por criterio, si el cambio muestra que se cumplió, para que sepas dónde mirar primero. | Diz, critério por critério, se a mudança mostra que foi cumprido, para você saber onde olhar primeiro. |
| `judge.good_2` | Warns you when the change seems to have removed, skipped or weakened a test. | Te avisa cuando el cambio parece haber borrado, saltado o debilitado una prueba. | Avisa quando a mudança parece ter apagado, pulado ou enfraquecido um teste. |
| `judge.good_3` | Gives a second look at what the reviewer asks to fix: whether that problem is visible in the code. | Da una segunda mirada a lo que el revisor pide corregir: si ese problema se ve en el código. | Dá um segundo olhar ao que o revisor pede para corrigir: se o problema aparece no código. |
| `judge.good_4` | Keeps score against what really happened, so you decide how far to believe it. | Lleva la cuenta frente a lo que de verdad pasó, para que decidas cuánto creerle. | Faz a conta contra o que de fato aconteceu, para você decidir quanto acreditar. |
| `judge.not` | It does not replace the reviewer, approve or send back tasks, or run your code or tests. It sees only the change, sometimes only part of it, and it can be wrong. | No reemplaza al revisor, no aprueba ni devuelve tareas, y no ejecuta tu código ni tus pruebas. Ve solo el cambio, a veces solo una parte, y puede equivocarse. | Não substitui o revisor, não aprova nem devolve tarefas e não executa seu código nem seus testes. Vê só a mudança, às vezes só parte dela, e pode errar. |
| `judge.opt_jev` | Jev. Closed, paid: at most about US$0.002 per attempt. Your code goes to OpenRouter and TypeSafe, on an endpoint that keeps nothing. | Jev. Cerrado, de pago: como mucho unos US$0,002 por intento. Tu código va a OpenRouter y TypeSafe, por un acceso que no guarda nada. | Jev. Fechado, pago: no máximo cerca de US$0,002 por tentativa. Seu código vai para OpenRouter e TypeSafe, por um acesso que não guarda nada. |
| `judge.opt_decider` | pplx-decider. Open weights, free on OpenRouter today, with a limit of 50 requests a day (1,000 after buying 10 credits). Your code goes to OpenRouter and Perplexity; we could not find what the free access keeps. | pplx-decider. Pesos abiertos, hoy gratis en OpenRouter, con tope de 50 pedidos por día (1.000 tras comprar 10 créditos). Tu código va a OpenRouter y Perplexity; no encontramos qué guarda el acceso gratuito. | pplx-decider. Pesos abertos, hoje grátis no OpenRouter, com limite de 50 pedidos por dia (1.000 após comprar 10 créditos). Seu código vai para OpenRouter e Perplexity; não encontramos o que o acesso grátis guarda. |
| `judge.opt_typesafe` | Jev with your own TypeSafe key. Closed, paid: at most about US$0.005 per attempt. Your code goes to TypeSafe. They say they do not train on it without your consent; they delete it only if you asked them for zero retention. | Jev con tu propia clave de TypeSafe. Cerrado, de pago: como mucho unos US$0,005 por intento. Tu código va a TypeSafe. Dicen que no entrenan con él sin tu permiso; solo no lo conservan si les pediste retención cero. | Jev com sua própria chave da TypeSafe. Fechado, pago: no máximo cerca de US$0,005 por tentativa. Seu código vai para a TypeSafe. Dizem que não treinam com ele sem sua permissão; só não o guardam se você pediu retenção zero. |
| `judge.opt_9router` | 9router. Your own router passes the questions to the provider the model's name points to; your code goes to whatever provider you connected there. | 9router. Tu propio router pasa las preguntas al proveedor que indica el nombre del modelo; tu código va al proveedor que hayas conectado ahí. | 9router. Seu próprio roteador repassa as perguntas ao provedor indicado pelo nome do modelo; seu código vai para o provedor que você conectou lá. |
| `judge.opt_own` | My own address. Kev or another decision model on your machine or GPU: the code stays where you point. The small ones are clearly less accurate. An ordinary chat model will not work. | Mi propia dirección. Kev u otro modelo de decisión en tu equipo o GPU: el código se queda donde apuntes. Los pequeños aciertan bastante menos. Un modelo de chat común no sirve. | Meu próprio endereço. Kev ou outro modelo de decisão no seu computador ou GPU: o código fica onde você apontar. Os pequenos acertam bem menos. Um modelo de chat comum não serve. |
| `judge.consent` | The judge will send this project's changes to {destination} at {address} (model {model}). Each time it can send the whole change, with its file names, the task's title and criteria, and the reviewer's blocking findings. | El juez enviará los cambios de este proyecto a {destination} en {address} (modelo {model}). Cada vez puede enviar el cambio completo, con los nombres de sus archivos, el título y los criterios de la tarea, y lo que el revisor marca como bloqueante. | O juiz enviará as mudanças deste projeto para {destination} em {address} (modelo {model}). A cada vez ele pode enviar a mudança inteira, com os nomes dos arquivos, o título e os critérios da tarefa, e o que o revisor marca como bloqueante. |
| `judge.few` | Not enough tasks to compare yet ({n} of {min}). | Todavía no hay tareas suficientes para comparar ({n} de {min}). | Ainda não há tarefas suficientes para comparar ({n} de {min}). |
| `judge.agreed` | Agreed in {agreed} of {compared} tasks. Of {problems} with a problem, it had warned of {warned}. | Coincidió en {agreed} de {compared} tareas. De {problems} con problema, había avisado de {warned}. | Coincidiu em {agreed} de {compared} tarefas. Das {problems} com problema, avisou de {warned}. |

Prices and limits are dated 2026-12-26 (ARCH 009): the implementer checks them again and
says so if they moved.

## Rules every task here follows

- Tests first, seen failing (checklist rule 24). No `time.Sleep`, no wall clock.
- Tests never reach a network: an `httptest` server on loopback.
- No key in a test, fixture, log, event, error text or screen.
- With `verify.judge.destination` empty, runs, files, events and screens are as before.
- Words on screen in `en`, `es`, `pt`. No new dependency. Never open the app.

## F32.1 — Package: the judge

### F32.1.T1 — Speak System One

New leaf package `internal/judge`: the request and response of ARCH 009 *Providers*,
`Ask(ctx, Destination, state, questions) (Reply, error)`, the yes/no/unsure thresholds
and the fixed failure words. `Destination` is URL, model, key and OpenRouter's `provider`
preferences; the `Reply` carries the model the answer names. No redirects, one try, 1 MiB cap, no response body in any error. Fixtures in
`testdata/` are written from the public docs; its README says so and links them.

Done when: these tests pass and were seen failing first, in `internal/judge/client_test.go`
— the request body and `Authorization` sent; `provider` only when set; noul parsed, with
and without `confidence`, and OpenRouter's `usage.cost`; a `refusal`, a missing answer, a
wrong type, `p` outside 0..1, non-JSON and an oversized body are "nonsense"; 401, 402/429,
404 and 500 each give their word; a redirect is not followed and the key reaches no second
host; a cancelled context returns at once; no error text holds the key or the body.

Verify: `go test ./internal/judge`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: One small HTTP client with every failure named.
- **Dependencies**:
- **Files**:
  - `internal/judge/client.go`
  - `internal/judge/client_test.go`
  - `internal/judge/testdata/README.md`

### F32.1.T2 — Config keys

`verify.judge.*` as ARCH 009 *Config*: a suggested destination and model and the
tuning keys, validated
(`block: true` is refused until F33: "not available yet"). There is no address key. Add
the section to `docs/CONFIG.md`, with the limits and data terms of ARCH 009 and their date.

Done when: these tests pass and were seen failing first, in `internal/config/config_test.go`
— the suggestion kept as written; each bound; an unknown
destination; a model id with a space; a
`url` key under `verify.judge` warns as unknown; `config.Set` saves destination and model;
a config without the block loads as before.

Verify: `go test ./internal/config`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Keys and their validation.
- **Dependencies**:
- **Files**:
  - `internal/config/config.go`
  - `internal/config/load.go`
  - `internal/config/config_test.go`
  - `docs/CONFIG.md`

### F32.1.T3 — Keys, address and approval

ARCH 009 *Privacy, approval and keys*. `internal/judge/store.go`: `~/.orch/judge.json`,
0600, atomic, one key per destination, with the address rule; changing the address drops
its key and every approval of that destination. The file also keeps each project's
choice (`on`, destination, model), which is what runs. `internal/approvals`: `File.Judge` by project key and
destination (origin, model, URL), approve, revoke, check, reusing `Origin`,
`Outside` and `Printable`. Add `.orch/judge.json` and `.orch/credentials` to the
sandbox's `privateHome`.

Done when: these tests pass and were seen failing first —
in `internal/judge/store_test.go`: mode 0600 in a 0700 folder; unknown fields kept;
changing the address drops its key; `http` accepted for loopback and private addresses
and refused for a public one; a relative HOME refused;
in `internal/approvals/approvals_test.go`: another model, destination or origin is not
approved; revoke; OCR and hooks entries survive;
in `internal/sandbox/sandbox_test.go`: no rule reaches either file.

Verify: `go test ./internal/judge ./internal/approvals ./internal/sandbox`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Secrets and consent; the pattern exists in approvals.
- **Dependencies**: F32.1.T1
- **Files**:
  - `internal/judge/store.go`
  - `internal/judge/store_test.go`
  - `internal/approvals/approvals.go`
  - `internal/approvals/approvals_test.go`
  - `internal/sandbox/sandbox.go`
  - `internal/sandbox/sandbox_test.go`

### F32.1.T4 — What is asked

ARCH 009 *What it is shown*, as pure functions in `internal/verify/judgeask.go`: criteria
from the spec section or the description; the requests (state and questions) from the
per-file diffs, the room and `max_requests`; merging the answers, with `partial` and
`not_seen`.

Done when: these tests pass and were seen failing first, in
`internal/verify/judgeask_test.go` — criteria in the four headings, bulleted and split by
`;`, over a real task of `specs/f30-review-e2e-hooks.md`, more than 10, none; a diff that
fits is one request; a large one is split per criterion by shared words; no request
exceeds the room; a "no" over an incomplete view is `not_seen` and a "yes" is partial; a
test hunk left out makes "not weakened" `not_seen`; one window's "yes" wins; a single
file over the room is cut and counts as omitted; text in the diff never reaches
`instructions`.

Verify: `go test ./internal/verify`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: The part that decides whether the answers mean anything.
- **Dependencies**: F32.1.T1
- **Files**:
  - `internal/verify/judgeask.go`
  - `internal/verify/judgeask_test.go`

### F32.1.T5 — Ask it beside the review

ARCH 009 *Where it runs*. `contract.JudgeOpinion` (provider, model, answers with id, kind,
text, `p`, answer; partial, unavailable, duration, input tokens, cost) and
`VerifyResult.Opinion`. `Verifier` gains a `Judge` value (destination, approved, allowed
by budget, grace), nil when off. `internal/verify/judge.go` applies the OCR rule for
secrets (`change`, `secretPath`, `keptFromOCR`, `guard.MaySend`) and `sameModel`. `check`
is restructured so the judge also runs with `verify.review: false`; then asks about
blocking findings.

Done when: these tests pass and were seen failing first, in
`internal/verify/judge_test.go`, against a loopback server and a fake reviewer — off: the
result is as today and nothing is requested; **not approved requests nothing**; a secret
on a removed line, in the description, or a changed `.env` requests nothing; a `.env`
kept from the copy is in no body; the server sees the request while the reviewer is still
running; a server that never answers leaves the review's result and failure unchanged and
ends at the grace, with no sleeping; 500, 429 and nonsense give an opinion with its word
and an empty `Failure`; failed commands and `SkipReview` ask nothing; review off still
asks; the writer's own model is not asked; blocking findings are asked about.

Verify: `go test ./internal/verify ./internal/contract`

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Concurrency inside the gate, where a mistake would delay or fail tasks.
- **Dependencies**: F32.1.T2, F32.1.T3, F32.1.T4
- **Files**:
  - `internal/contract/contract.go`
  - `internal/verify/verify.go`
  - `internal/verify/judge.go`
  - `internal/verify/judge_test.go`

### F32.1.T6 — Record it

ARCH 009 *Data*. The engine builds `Verifier.Judge` from config, personal file, approvals
and the budget gate (backend `judge`); records `judge` in the verify events and the
evidence, no migration (the events are the record), and a spend
row under `state.JudgeSpendID`, which is synthetic and counts for its task like a
review's. A re-verify keeps the first opinion. `orch run` prints one line: who is asked,
or how to approve.

Done when: these tests pass and were seen failing first —
in `internal/engine/verifygate_test.go`: the event and the spend
row; an unavailable opinion changes no status, attempt count or retry; the re-verify keeps
it; off writes none of it;
in `internal/state`: `JudgeSpendID` is synthetic; the event field is declared;
in `internal/evidence/evidence_test.go`: kept, and absent when off;
in `internal/project/metrics_test.go` and `internal/usage`: the cost is the task's and
it is nobody's attempt.

Verify: `go test ./internal/engine ./internal/state ./internal/evidence ./internal/project ./internal/usage ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: Additive records across the engine and state.
- **Dependencies**: F32.1.T5
- **Files**:
  - `internal/engine/fromproject.go`
  - `internal/engine/verifygate.go`
  - `internal/engine/verifygate_test.go`
  - `internal/state/syntheticspend.go`
  - `internal/state/eventfields.go`
  - `internal/evidence/evidence.go`
  - `internal/evidence/evidence_test.go`
  - `internal/project/metrics.go`
  - `internal/project/metrics_test.go`
  - `internal/usage/usage.go`
  - `internal/cli/run.go`

### F32.1.T7 — `orch judge` and `orch approve judge`

`orch judge use <destination> [--model] [--address]` saves the person's choice for the
project and turns it on; `orch judge on|off` flips it (off keeps choice, key and
approval). `orch judge key <openrouter|typesafe|own|9router>` reads the key from a terminal without echo (or
stdin), `orch judge key --remove`, `orch judge test` (a built-in example: a ten-line diff
that skips a test and two criteria; prints the answers; sends nothing of the project; works for every
destination),
`orch judge status [--json]` (never the key). `orch approve judge` shows
`judge.consent` for the person's choice (or the project's suggestion) and waits for `yes`,
which also turns it on; `--revoke` removes it. Both refuse when
`ORCH_TASK_ID` is set. Rows in `docs/CLI.md`.

Done when: these tests pass and were seen failing first, in `internal/cli/judge_test.go`
— the key is in no output, with and without `--json`; a task's agent is refused; no
terminal, no approval; `test` asks only the built-in example and reports each failure
word; `status` with nothing set.

Verify: `go test ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: Commands over the store and the client.
- **Dependencies**: F32.1.T2, F32.1.T3
- **Files**:
  - `internal/cli/judge.go`
  - `internal/cli/judge_test.go`
  - `internal/cli/approve.go`
  - `internal/cli/root.go`
  - `docs/CLI.md`

### F32.1.T8 — Doctor

One check, `verify.judge`: skip when off; warn when `verify.enabled` is off, not approved,
no key or no address, or the `:free` daily limit applies; say the destination and model.
It makes no request (that is `orch judge test`, which spends).

Done when: these tests pass and were seen failing first, in
`internal/doctor/judge_test.go` — each state, no request made, no key in the text.

Verify: `go test ./internal/doctor ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 1h
- **Reason**: One informing check.
- **Dependencies**: F32.1.T7
- **Files**:
  - `internal/doctor/judge.go`
  - `internal/doctor/judge_test.go`
  - `internal/cli/doctor.go`

### F32.1.T9 — Compare and serve

ARCH 009 *Data*: `internal/project/judge.go` computes the comparison; `Steer.SendBack`
and the line-comment batch record `operator_sent_back`; `GET /api/judge` (operator only)
answers `{configured:{destination, model, url, approved, key_set},
tasks:{id:{concern, attempt, reasons}}, agreement:{compared, agreed, problems, warned, warnings,
min:20, block_offer}}`. `block_offer` follows ARCH 009 *Allow it to block*. The
stakeholder snapshot and portal carry nothing of the judge.

Done when: these tests pass and were seen failing first —
in `internal/project/judge_test.go`: first attempt only; reviewer, CI and send-back are
problems; unfinished and no-call are not counted; another destination or model is apart; the four
conditions of `block_offer` at their edges;
in `internal/project/review_test.go`: the event;
in `internal/dashboard/judgeroute_test.go`: the shape, no key, a stakeholder is refused;
in `internal/publish/snapshot`: a project with opinions publishes none.

Verify: `make web && go test ./internal/project ./internal/dashboard ./internal/publish/...`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: The number people will believe; it has to be exact.
- **Dependencies**: F32.1.T6
- **Files**:
  - `internal/project/judge.go`
  - `internal/project/judge_test.go`
  - `internal/project/review.go`
  - `internal/project/review_test.go`
  - `internal/project/comments.go`
  - `internal/dashboard/judgeroute.go`
  - `internal/dashboard/judgeroute_test.go`
  - `internal/dashboard/routes.go`
  - `internal/publish/snapshot/evidence_test.go`

## F32.2 — Package: the desktop app

### F32.2.T1 — What the window may do

`desktop/judge.go`, bound to the window only, as `desktop/personal.go`: read (never the
key), set a key or own address, remove, approve what was shown, revoke, and test. Refused
for a server folder (its commands are returned instead) and for a task's agent.
Regenerate the bindings.

Done when: these tests pass and were seen failing first, in `desktop/judge_test.go` — no
returned value holds the key; approve refuses when what was shown changed; a server folder
returns the two commands, path quoted; `ORCH_TASK_ID` refused; no HTTP route and no MCP
tool reaches it.

Verify: `cd desktop && go test ./...`

- **Model**: claude/sonnet
- **Estimate**: 3h
- **Reason**: The window side of secrets and consent.
- **Dependencies**: F32.1.T7, F32.1.T9
- **Files**:
  - `desktop/judge.go`
  - `desktop/judge_test.go`
  - `desktop/main.go`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/judge.ts`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/models.ts`
  - `desktop/frontend/bindings/github.com/Guria-Studio/orch/desktop/index.ts`

### F32.2.T2 — Settings › Judge

A section of its own, lazy like the others. The owner approved this screen; where it
differs from *Words on screen*, from ARCH 009 or from the other tasks here, this wins.

- **Header**: "Judge", an "optional" tag and an on/off switch at the right, off by default.
  One line: it answers yes-or-no questions about each finished task and only gives an
  opinion. "How it helps" opens the four benefits (`judge.good_1`..`4`, shortened) and the
  limits: it does not replace the reviewer, approves and sends back nothing, sees only the
  change, sometimes only a part, and can be wrong.
- **When**: after a task's checks pass, beside the reviewer, before the push. With
  `verify.enabled` off, say the judge has nothing to run on and where to turn it on.
- **Where to use it**: four cards: OpenRouter, TypeSafe, Your machine (`own`), 9router.
- **Address**: only for Your machine and 9router, editable (9router's default is
  `http://localhost:20128`).
- **Model name**: always a free text field, with suggestions under it as buttons. Suggestions,
  address, whether a key is needed and price tag come from the window's read, not from a
  list in the frontend. OpenRouter: `typesafe/jev-1.16` (default),
  `perplexity/pplx-decider-v1.3:free`. 9router: `openrouter/typesafe/jev-1.13`,
  `oc/jev-1.13-free`.
- **Key**: missing, saved or optional, and a button to add or change it; write only.
- **Your code**: one line, who receives it (in 9router, the chosen model's provider).
  A price only where it is known, else "depends on the model".
- **Test with an example**: its answers, or why it failed.
- **The person's choice**: on or off, destination and model are kept per project folder on
  their machine (`~/.orch/judge.json`); `config.yaml` only suggests what is preselected,
  shown as "suggested by this project", off. Off keeps choice, key and approval.
- **Approval**: turning it on asks for it, naming destination, address and model, unless that
  is approved already. Another destination, model or address leaves it off until approved.
  No switching on without a model, or without a key where one is needed.
- **Certainty**: from `p`, the probability of yes: p for a yes, 1-p for a no, as "94% sure";
  nothing for not sure or not seen. The answering model is named when it differs.
- **Server project**: no key field, its state, and the commands to run there (`orch judge use`,
  `orch judge key`, `orch approve judge`, `orch judge on|off`), the path quoted.

The window's calls (`desktop/judge.go`) and `GET /api/judge` live in
`desktop/frontend/src/judge.ts`. The agreement line stays. A server with an older orch says
to update it. Add the section to `prefs.ts`.

Done when: these tests pass and were seen failing first, in
`desktop/frontend/src/shell/SettingsJudge.test.tsx` and `judge.test.ts` — nothing is saved
or sent by opening it; the key field is empty on reread and its value is in no other text;
consent names destination and model; a server folder offers no key field; few and agreed
lines; the three languages have every key.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 5h
- **Reason**: The screen the owner asked for, with its consent.
- **Dependencies**: F32.2.T1
- **Files**:
  - `desktop/frontend/src/shell/SettingsJudge.tsx`
  - `desktop/frontend/src/shell/SettingsJudge.test.tsx`
  - `desktop/frontend/src/shell/Settings.tsx`
  - `desktop/frontend/src/shell/prefs.ts`
  - `desktop/frontend/src/judge.ts`
  - `desktop/frontend/src/judge.test.ts`
  - `desktop/frontend/src/i18n/judge.ts`
  - `desktop/frontend/src/i18n/parts/judge.ts`
  - `desktop/frontend/src/i18n/index.ts`

### F32.2.T3 — Its opinion on the task page

In the evidence block, under the reviewer's line: "Judge's opinion (model) · does not
block", one row per question with yes, no, not seen, not sure; how sure it is
of a yes or a no, from `p`; "partial" and the steering warning when so;
"no answer: reason" in the muted tone, never red. Model text is plain text. Nothing when
the evidence has none. The block is its own lazy chunk (`TaskJudge.tsx`).

Done when: these tests pass and were seen failing first, in
`desktop/frontend/src/shell/TaskEvidence.judge.test.tsx` — each answer; unavailable;
partial; steering; no judge, no block; three languages.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One block on an existing card.
- **Dependencies**: F32.2.T2
- **Files**:
  - `desktop/frontend/src/shell/TaskEvidence.tsx`
  - `desktop/frontend/src/shell/TaskJudge.tsx`
  - `desktop/frontend/src/shell/TaskEvidence.judge.test.tsx`
  - `desktop/frontend/src/testRuns.ts`
  - `desktop/frontend/src/i18n/parts/judge.ts`
  - `desktop/frontend/src/i18n/judge.ts`

### F32.2.T4 — One mark on the card

A task card shows a small chip "Judge: look" only when `/api/judge` says `concern`, with
the reason on hover and focus (`tasks.<id>.reasons`, the questions behind it; without them,
"open the task"). It is added beside what the card says, never in its place. Nothing for clean, unsure, no answer, off, or an older server.

Done when: these tests pass and were seen failing first, in
`desktop/frontend/src/shell/Tasks.judge.test.tsx` — concern shows it; every other case
shows nothing; a failed read changes no card; three languages.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One chip from one read.
- **Dependencies**: F32.2.T3
- **Files**:
  - `desktop/frontend/src/shell/Tasks.tsx`
  - `desktop/frontend/src/shell/Tasks.judge.test.tsx`
  - `desktop/frontend/src/judge.ts`
  - `desktop/frontend/src/i18n/parts/judge.ts`

## F32.3 — Package: the manuals

### F32.3.T1 — Say how to turn it on

A short section in the three manuals and in `desktop/README.md`: what it gives and does
not, the three choices with their dated prices and data terms (ARCH 009), how to serve Kev
with `kev.serve` or llama.cpp (and that pplx-decider-flash does not work on stock
llama.cpp), server projects, and `budgets.yaml`'s `judge` entry.

Done when: every command written here exists in `docs/CLI.md` and
`go test ./internal/cli` passes.

Verify: `go test ./internal/cli`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: Words from a written source.
- **Dependencies**: F32.1.T8, F32.2.T4
- **Files**:
  - `docs/MANUAL.en.md`
  - `docs/MANUAL.es.md`
  - `docs/MANUAL.pt.md`
  - `desktop/README.md`

## Manual check

For the maintainer, on a Mac, with their own keys (steps 2 and 3 spend money or quota).
Agents never open the app.

1. Turned off: a run and every screen are as before.
2. Test each destination from Settings. Confirm that OpenRouter accepts both with data
   collection denied (and Jev with zero retention); if it refuses pplx-decider's free
   endpoint, take decision 2 of ARCH 009 before release. Save the three real answers
   (no key) over `internal/judge/testdata/`.
3. Run a task that skips a test: the reviewer acts as before, the judge's answers appear.
4. Stop the local server and run a task: it ends as usual and says "no answer".
