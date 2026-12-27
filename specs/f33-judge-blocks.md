---
type: spec
project_id: orch
phase: 33
version: 0.1
depends_on:
  - docs/arch/009-judge.md
  - specs/f32-judge.md
consumed_by:
  - orch-atomizer
generated_by: orch-spec
generated_at: 2026-12-26
title: Let the judge send tasks back
---

# F33 — Let the judge send tasks back

**Do not atomize until F32 has run on real tasks and the owner asks.** Off by default, and
offered only when the record of ARCH 009 *Allow it to block* holds.

## F33.1 — Package: blocking

### F33.1.T1 — A sure "no" sends the task back

`verify.judge.block: true` is accepted. After the review, a full criterion "no" at
p ≤ 0.1 or test weakened "yes" at p ≥ 0.9 joins the failure, as data about the code, with
the criterion; it counts in `verify.max_attempts`. With `block`, the verify waits for the
judge up to `timeout_s`; no answer, unsure, partial or not seen never blocks. It only
adds: a reviewer's failure stays. The engine honours `block` only while `block_offer`
holds for this choice and model, and says why when it does not.

Done when: these tests pass and were seen failing first — in
`internal/verify/judge_test.go`: each edge of p; partial, unavailable and timeout pass;
the reviewer's failure is kept; in `internal/engine/verifygate_test.go`: blocked after
`max_attempts`; no offer, no block; in `internal/config/config_test.go`: the key loads.

Verify: `go test ./internal/verify ./internal/engine ./internal/config`

- **Model**: claude/sonnet
- **Estimate**: 4h
- **Reason**: It can now stop a task.
- **Dependencies**: F32.1.T9, F32.3.T1
- **Files**:
  - `internal/verify/judge.go`
  - `internal/verify/judge_test.go`
  - `internal/engine/fromproject.go`
  - `internal/engine/verifygate_test.go`
  - `internal/config/load.go`
  - `internal/config/config_test.go`
  - `docs/CONFIG.md`

### F33.1.T2 — Offer it in Settings

When `block_offer` is true, Settings › Judge shows the record and a switch "Let the judge
send tasks back", with what it costs: more retries, and it can be wrong. Otherwise the
switch is absent and one line says what is still missing. A send-back by the judge says so
on the task page.

Done when: these tests pass and were seen failing first, in
`desktop/frontend/src/shell/SettingsJudge.test.tsx` — absent without the offer; saved only
on the person's click; on can always be turned off; three languages.

Verify: `cd desktop/frontend && pnpm install --frozen-lockfile && pnpm typecheck && pnpm test && pnpm build && node scripts/chunk-budget.mjs`

- **Model**: claude/sonnet
- **Estimate**: 2h
- **Reason**: One switch with its condition.
- **Dependencies**: F33.1.T1
- **Files**:
  - `desktop/frontend/src/shell/SettingsJudge.tsx`
  - `desktop/frontend/src/shell/SettingsJudge.test.tsx`
  - `desktop/frontend/src/i18n/parts/judge.ts`
