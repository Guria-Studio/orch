import { addMessages, fmt, t } from ".";
import type { JudgeAnswer } from "../judge";
import * as judge from "./parts/judge";

// The judge's messages load with Settings' chunk and the task page's judge
// block, not with the main entry (scripts/chunk-budget.mjs).
addMessages(judge);

// orch's fixed words for why there is no answer (internal/judge's Failure); a
// word from a newer orch is shown as it is.
const FAILURES: Record<string, keyof typeof judge.en> = {
  "not approved": "judge.fail_not_approved",
  "no key": "judge.fail_no_key",
  "the change holds a secret": "judge.fail_secret",
  "the judge model wrote this task": "judge.fail_own",
  "timed out": "judge.fail_timeout",
  "refused the key": "judge.fail_key",
  "over its quota or budget": "judge.fail_quota",
  "no endpoint for this model": "judge.fail_endpoint",
  "address not allowed": "judge.fail_address",
  "this model does not answer questions": "judge.fail_questions",
  "service down": "judge.fail_down",
  "answered nonsense": "judge.fail_nonsense",
  "nothing to ask": "judge.fail_nothing",
};

export const noAnswer = (failure: string) => t("judge.no_answer", { reason: FAILURES[failure] ? t(FAILURES[failure]) : failure });

// Where the engine says it saw what looks like a secret (contract's secret_in).
const PLACES: Record<string, keyof typeof judge.en> = {
  title: "judge.in_title",
  description: "judge.in_description",
  "spec section": "judge.in_spec",
  criteria: "judge.in_criteria",
  "file names": "judge.in_file_names",
  diff: "judge.in_diff",
  "a secret or protected file": "judge.in_protected",
  "a review finding": "judge.in_finding",
};

/** Why there is no answer, naming where the secret was when the engine told. */
export function whyNotRun(failure: string, secretIn?: string[] | null) {
  if (failure !== "the change holds a secret" || !secretIn?.length) return noAnswer(failure);
  return t("judge.secret_in", { where: secretIn.map((w) => (PLACES[w] ? t(PLACES[w]) : w)).join(", ") });
}

/** "yes", "not sure", …, and how sure it is of a yes or a no: p is the probability of yes. */
export function answerText(answer: JudgeAnswer, p?: number) {
  const word = t(answer === "yes" || answer === "no" || answer === "not_seen" ? `judge.answer_${answer}` : "judge.answer_unsure");
  if (typeof p !== "number" || (answer !== "yes" && answer !== "no")) return word;
  return `${word} · ${t("judge.sure", { percent: fmt.percent(answer === "yes" ? p : 1 - p) })}`;
}
