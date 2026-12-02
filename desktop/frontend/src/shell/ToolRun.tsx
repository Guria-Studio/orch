import { useId, useState, type ReactNode } from "react";
import { ChevronRight, LoaderCircle, Pencil, Wrench, X } from "lucide-react";
import type { Item } from "../chat";
import { runSentence, summarizeRun } from "../chatView";
import { useT } from "../i18n";

// Consecutive tool calls folded under one sentence ("Read 3 files, searched 2
// times"). The header toggles the per-call rows (`children`); an edit, a failed
// call or a permission waiting for an answer stays flagged on the header, and a
// permission waiting opens the run until the person closes it themselves.
export function ToolRun({ items, busy, children }: { items: Item[]; busy: boolean; children: ReactNode }) {
  const t = useT();
  const s = summarizeRun(items);
  const [choice, setChoice] = useState<boolean | undefined>();
  const open = choice ?? s.awaiting > 0;
  const live = busy && s.active;
  const body = useId();
  return (
    <div className={`rounded-lg border bg-card/60 ${s.failed ? "border-red-500/30" : s.awaiting ? "border-accent/50" : "border-line"}`}>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={body}
        title={t(open ? "chat.run.collapse" : "chat.run.expand")}
        onClick={() => setChoice(!open)}
        className="flex w-full items-center gap-2 px-3 py-2 text-left text-[13px] hover:bg-muted/40"
      >
        {live ? <LoaderCircle className="size-3.5 shrink-0 animate-spin text-muted-fg" /> : <Wrench className="size-3.5 shrink-0 text-muted-fg" />}
        <span className="min-w-0 truncate font-medium">{runSentence(s, live)}</span>
        {s.edited && <span title={t("chat.run.edited")} className="shrink-0"><Pencil aria-label={t("chat.run.edited")} className="size-3 text-emerald-500" /></span>}
        {s.failed > 0 && (
          <span title={s.failedTitles.join("\n")} className="flex shrink-0 items-center gap-1 rounded bg-red-500/15 px-1.5 py-0.5 text-2xs text-red-300">
            <X className="size-3" /> {t("chat.run.failed", { count: s.failed })}
          </span>
        )}
        {s.awaiting > 0 && <span className="shrink-0 rounded bg-accent/15 px-1.5 py-0.5 text-2xs text-accent">{t("chat.run.awaiting")}</span>}
        <ChevronRight className={`ml-auto size-3.5 shrink-0 text-muted-fg transition-transform ${open ? "rotate-90" : ""}`} />
      </button>
      {open && (
        <div id={body} className="space-y-2 border-t border-line p-2">
          {children}
        </div>
      )}
    </div>
  );
}
