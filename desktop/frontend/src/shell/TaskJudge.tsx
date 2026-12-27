import { useId } from "react";
import { useT } from "../i18n";
import "../i18n/judge";
import { answerText, noAnswer } from "../i18n/judge";
import type { JudgeAnswer } from "../judge";
import type { JudgeOpinion } from "../testRuns";

// The judge's opinion in a task's evidence (F32.2.T3), a chunk of its own: most
// tasks have none. Every text of it is shown as plain text, and nothing of it
// is coloured as a failure: it blocks nothing.
export default function TaskJudge({ judge }: { judge: JudgeOpinion }) {
  const t = useT();
  const title = useId();
  const answers = judge.answers ?? [];
  const steered = answers.some((a) => a.kind === "steer" && a.answer === "yes");
  const rows = answers.filter((a) => a.kind !== "steer");
  return (
    <div role="group" aria-labelledby={title} className="space-y-1 text-xs">
      <p id={title} className="font-medium">
        {t("judge.opinion", { model: judge.reported_model || judge.model || judge.provider || "?" })}
      </p>
      {judge.unavailable ? (
        <p className="break-words text-muted-fg">{noAnswer(judge.unavailable)}</p>
      ) : (
        <>
          {steered && <p className="text-amber-300">{t("judge.steer")}</p>}
          {judge.partial && <p className="text-muted-fg">{t("judge.partial")}</p>}
          <ul className="space-y-0.5">
            {rows.map((a) => (
              <li key={a.id} className="flex gap-3">
                <span className="min-w-0 flex-1 break-words">{a.kind === "tests" ? t("judge.q_tests") : a.kind === "finding" ? t("judge.q_finding", { text: a.text }) : a.text}</span>
                <span className="shrink-0 text-muted-fg">{answerText(a.answer as JudgeAnswer, a.p)}
                  {a.partial ? ` · ${t("judge.partial_row")}` : ""}</span>
              </li>
            ))}
          </ul>
        </>
      )}
    </div>
  );
}
