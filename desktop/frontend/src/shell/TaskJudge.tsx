import { useId } from "react";
import { Check, CircleHelp, CircleSlash, Info, TriangleAlert } from "lucide-react";
import { useT } from "../i18n";
import "../i18n/judge";
import { answerText, whyNotRun } from "../i18n/judge";
import type { JudgeAnswer } from "../judge";
import type { JudgeOpinion } from "../testRuns";

type Row = NonNullable<JudgeOpinion["answers"]>[number];

// The engine's own rule for a concern (internal/project's callOf): a criterion
// "no" or a test weakened "yes". Their opposites are fine. A yes or no about
// anything else is only information; without one the judge does not know.
const callOf = (a: Row) => {
  if (a.held) return "held";
  if (a.answer !== "yes" && a.answer !== "no") return "unsure";
  if (a.kind !== "criterion" && a.kind !== "tests") return "info";
  return (a.kind === "tests") === (a.answer === "yes") ? "look" : "fine";
};

const MARKS = {
  look: { icon: TriangleAlert, label: "judge.row_look", className: "text-amber-300" },
  fine: { icon: Check, label: "judge.row_fine", className: "text-emerald-300/90" },
  info: { icon: Info, label: "judge.row_info", className: "text-sky-300" },
  unsure: { icon: CircleHelp, label: "judge.row_unsure", className: "text-muted-fg" },
  held: { icon: CircleSlash, label: "judge.row_not_asked", className: "text-muted-fg" },
} as const;

// The judge's opinion in a task's evidence (F32.2.T3), a chunk of its own: most
// tasks have none. Every text of it is shown as plain text, and nothing of it
// is red as a failure is: it blocks nothing. Concerns come first.
export default function TaskJudge({ judge }: { judge: JudgeOpinion }) {
  const t = useT();
  const title = useId();
  const answers = judge.answers ?? [];
  const steered = answers.some((a) => a.kind === "steer" && a.answer === "yes");
  const rows = answers.filter((a) => a.kind !== "steer").sort((a, b) => Number(callOf(b) === "look") - Number(callOf(a) === "look"));
  return (
    <div role="group" aria-labelledby={title} className="space-y-1 text-xs">
      <p id={title} className="font-medium">
        {t("judge.opinion", { model: judge.reported_model || judge.model || judge.provider || "?" })}
      </p>
      {judge.unavailable ? (
        <p className="break-words text-muted-fg">{whyNotRun(judge.unavailable, judge.secret_in)}</p>
      ) : (
        <>
          {steered && <p className="text-amber-300">{t("judge.steer")}</p>}
          {judge.partial && <p className="text-muted-fg">{t("judge.partial")}</p>}
          <ul className="space-y-0.5">
            {rows.map((a) => {
              const mark = MARKS[callOf(a)];
              return (
                <li key={a.id} className="flex gap-2">
                  <span className={`flex w-20 shrink-0 items-start gap-1 font-medium ${mark.className}`}>
                    <mark.icon aria-hidden="true" className="mt-0.5 size-3 shrink-0" strokeWidth={2} />
                    {t(mark.label)}
                  </span>
                  <span className="min-w-0 flex-1 break-words">{a.held ? t("judge.q_held") : a.kind === "tests" ? t("judge.q_tests") : a.kind === "finding" ? t("judge.q_finding", { text: a.text }) : a.text}</span>
                  <span className="max-w-[45%] min-w-0 text-right break-words text-muted-fg">
                    {a.held ? t("judge.held_why") : a.answer === "not_seen" ? t("judge.not_seen_why") : answerText(a.answer as JudgeAnswer, a.p)}
                    {a.partial ? ` · ${t("judge.partial_row")}` : ""}
                  </span>
                </li>
              );
            })}
          </ul>
        </>
      )}
    </div>
  );
}
