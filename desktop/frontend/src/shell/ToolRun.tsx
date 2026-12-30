import { useId, useState, type ReactNode } from "react";
import { ChevronRight, Pencil } from "lucide-react";
import type { Item } from "../chat";
import { runSentence, runState, summarizeRun } from "../chatView";
import { useT } from "../i18n";
import { detailClass, rowClass, StatusDot, StatusText } from "./ToolRow";

// Consecutive tool calls folded under one summary row ("Read 3 files, searched
// 2 times"), with no box: the run's dot, the sentence, and the per-call rows
// (`children`, one per item) behind a left rule when it is opened. An edit, a
// failed call or a permission waiting for an answer stays flagged on the row.
// It opens by itself while a permission waits or when a call carries a diff,
// until the person toggles it.
//
// While the run is live and closed, the call running now shows under the
// summary: the sentence says what kind of work is going on, the row says which
// file or command, and the thread grows by one row instead of the whole run.
export function ToolRun({ items, busy, children }: { items: Item[]; busy: boolean; children: ReactNode[] }) {
  const t = useT();
  const s = summarizeRun(items);
  const hasDiff = items.some((it) => it.kind === "tool" && it.body.some((b) => b.type === "diff"));
  const [choice, setChoice] = useState<boolean | undefined>();
  const open = choice ?? (s.awaiting > 0 || hasDiff);
  const live = busy && s.active;
  const state = runState(s, live);
  const body = useId();
  let current = -1;
  if (live && !open)
    for (let i = items.length - 1; i >= 0; i--) {
      const it = items[i];
      if (it.kind === "tool" && it.status !== "completed" && it.status !== "failed") {
        current = i;
        break;
      }
    }
  return (
    <div>
      <button
        type="button"
        aria-expanded={open}
        aria-controls={body}
        title={t(open ? "chat.run.collapse" : "chat.run.expand")}
        onClick={() => setChoice(!open)}
        className={`group ${rowClass}`}
      >
        <StatusDot state={state} />
        <span className="min-w-0 truncate font-medium text-fg/90">{runSentence(s, live)}</span>{" "}
        <StatusText state={state} />
        {s.edited && <Pencil aria-label={t("chat.run.edited")} className="size-3 shrink-0 text-emerald-500" />}
        {s.failed > 0 && (
          <span title={s.failedTitles.join("\n")} className="shrink-0 text-2xs text-red-400">
            {t("chat.run.failed", { count: s.failed })}
          </span>
        )}
        {s.awaiting > 0 && <span className="shrink-0 text-2xs text-accent-soft">{t("chat.run.awaiting")}</span>}
        <ChevronRight aria-hidden="true" className={`size-3 shrink-0 opacity-60 transition-transform group-hover:opacity-100 ${open ? "rotate-90" : ""}`} />
      </button>
      {open ? (
        <div id={body} className={`${detailClass} space-y-1`}>
          {children}
        </div>
      ) : (
        current >= 0 && <div className="ml-[2px] border-l border-line pl-3">{children[current]}</div>
      )}
    </div>
  );
}
