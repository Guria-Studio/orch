import { useId } from "react";
import { Scale } from "lucide-react";
import { useT } from "../i18n";
import "../i18n/judge";

// "Judge: look", its reason on hover and focus. The reasons are the project's
// or the model's words, so plain text.
export function JudgeChip({ reasons, onOpen }: { reasons: string[]; onOpen: () => void }) {
  const t = useT();
  const why = useId();
  return (
    <div className="group min-w-0 px-2 pb-1.5">
      <button
        type="button"
        onClick={onOpen}
        aria-describedby={why}
        className="inline-flex max-w-full items-center gap-1 rounded-full border border-amber-500/40 px-1.5 py-px text-3xs text-amber-300 hover:bg-muted"
      >
        <Scale className="size-3 shrink-0" strokeWidth={1.75} /> <span className="truncate">{t("judge.mark")}</span>
      </button>
      <span id={why} role="tooltip" className="mt-1 hidden text-2xs wrap-anywhere text-muted-fg group-focus-within:block group-hover:block">
        {reasons.length ? t("judge.mark_why", { reasons: reasons.join(" · ") }) : t("judge.mark_open")}
      </span>
    </div>
  );
}

export function JudgeSign({ id, count }: { id: string; count: number }) {
  const t = useT();
  const name = t("judge.mark_column", { count });
  return (
    <span id={id} role="img" aria-label={name} title={name} className="flex shrink-0 justify-center text-amber-300">
      <Scale aria-hidden="true" className="size-3.5" strokeWidth={1.75} />
    </span>
  );
}
