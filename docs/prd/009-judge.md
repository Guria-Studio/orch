---
type: prd
project_id: orch
version: 0.1
generated_by: orch-prd
generated_at: 2026-12-26
title: "The optional judge"
---

# The optional judge

## Problem

A task's change is judged by the repository's checks and by a reviewer that reads all of
it. Neither answers, in a form a person can scan, "was each acceptance criterion met?" or
"did this change weaken a test?". Decision models answer such closed questions in about a
second for a fraction of a cent. orch cannot yet say whether they are right on our work,
so the first version only gives an opinion and keeps the score.

## Who

Anyone running orch, each with their own keys, budget and hardware. It is off until that
person turns it on, on their machine.

## Goals

- **M1.** After a task's checks pass, the judge's answers are recorded and shown beside
  the reviewer's. They block nothing and delay nothing.
- **M2.** It is turned on and tested in the desktop app's Settings, which says in plain
  words what it gives, what it does not do and where the code goes.
- **M3.** orch compares the answers with what happened and shows one honest line.
- **M4 (later, F33).** The person may let it send tasks back, only once the record
  supports it.

## Requirements

1. **Destinations**, each with its own key, its own approval and its own list of models:
   **OpenRouter** (Jev, closed and paid, or pplx-decider, open weights), **TypeSafe**
   itself (Jev with the person's TypeSafe key), **my own address** (Kev, Ollama or another
   System One server on their machine or GPU) and **9router** (their router, which passes
   System One through). The model is free text in every destination, with suggestions.
2. **Questions**: each acceptance criterion; did the change remove, skip or weaken a
   test; is each blocking review finding visible in the code; does the change hold text
   addressed to a reviewer. It is never asked whether the change is good.
3. **Answers**: yes, no, unsure, did not see enough, or no answer with a reason. A
   missing, slow, rate-limited or nonsensical service is a visible "no answer", never a
   failed, blocked or retried task.
4. It is not the reviewer and does not replace it (`verify.reviewer` is unchanged).
5. A model never judges its own work.
6. Nothing is sent without this person's approval of this project, destination and model.
   Using it is each person's choice: on or off, the destination and the model are kept
   per project folder in their own `~/.orch`. A project may only suggest a destination and
   a model (never an address or a key), preselected for who has not chosen; alone it turns
   nothing on. Turning it off keeps the choice and the key and stops sending at once;
   revoking removes the approval. A change of
   destination, address or model asks again; changing an address drops its key.
   A change that holds a secret, or touches a secret or protected file, is not sent.
7. The person types the key; orch never shows or logs it; agents and hooks do not get it.
8. Spend is recorded, shown with the task's cost and can be capped in `budgets.yaml`.
9. Words in `en`, `es`, `pt`. The web dashboard shows nothing false (it need not show the
   judge).

## What it says to the person (Settings)

See *Words on screen* in `specs/f32-judge.md`: four benefits and what it does not do.

## Non-goals

Replacing the reviewer; approving or unblocking anything; planning (stays with Claude or
Codex); installing or starting a local model; judging pull requests of other people; a
judge in the web dashboard or in the stakeholder portal; tuning thresholds per project.

## Success

- With the judge off, a run, its files and every screen are as before.
- With it on and its service down, every task ends as it would have.
- After 20 compared tasks the person reads "agreed in X of Y tasks; of Z with a problem it
  had warned of W".
