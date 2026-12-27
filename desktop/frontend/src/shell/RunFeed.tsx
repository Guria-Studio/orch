import {
  AlertTriangle,
  ArchiveRestore,
  BookOpen,
  CheckCircle2,
  ChevronDown,
  ChevronRight,
  Clock,
  Dot,
  FileWarning,
  Flag,
  FlaskConical,
  Gauge,
  GitMerge,
  Hourglass,
  Info,
  Pencil,
  Play,
  ShieldAlert,
  SquarePlus,
  XCircle,
  type LucideIcon,
} from "lucide-react";
import { useState } from "react";
import { fmt, useT } from "../i18n";
import { deniedTasks, failedTasks, rowText, type FeedRow, type Severity } from "../runFeed";
import { useFold } from "../viewFold";

// The run panel's activity feed (runFeed.ts builds the rows). Folded, the
// default, it is one line: the latest event, and how many tasks had calls
// denied. Open, one line per event, newest first: an icon and colour by
// severity, the time, each task a chip that opens it, the row's words and its
// detail; the denied commands only on request. A long run keeps its newest
// MAX_ROWS rows in the DOM; the rest are in the log ("View log"), which takes
// the open list's place so the panel has one scroll.

export const MAX_ROWS = 200;

const TONE: Record<Severity, { icon: LucideIcon; fg: string; row: string }> = {
  ok: { icon: CheckCircle2, fg: "text-emerald-400", row: "" },
  info: { icon: Info, fg: "text-sky-400", row: "" },
  warn: { icon: AlertTriangle, fg: "text-yellow-400", row: "bg-yellow-500/10" },
  err: { icon: XCircle, fg: "text-red-400", row: "bg-red-500/10" },
  muted: { icon: Dot, fg: "text-muted-fg", row: "" },
};

// A few kinds read better with their own icon; the colour stays the severity's.
const KIND_ICON: Record<string, LucideIcon> = {
  dispatch: Play,
  ci_wait: Clock,
  ci_wait_n: Clock,
  ci_wait_again: Clock,
  pr_merged: GitMerge,
  merged_locally: GitMerge,
  dep_merged: GitMerge,
  budget_skip: Hourglass,
  budget_pause: Hourglass,
  budget_resumed: Hourglass,
  budget_alert: Gauge,
  denied: ShieldAlert,
  id_spoof_detected: ShieldAlert,
  spec_ref_warning: FileWarning,
  e2e_report: FlaskConical,
  branch_salvaged: ArchiveRestore,
  salvage_accepted: ArchiveRestore,
  task_added: SquarePlus,
  task_edited: Pencil,
  knowledge_edited: BookOpen,
  knowledge_used: BookOpen,
  run_ended: Flag,
};

const WORDS: Record<Severity, string> = { ok: "", info: "", warn: "text-yellow-200", err: "text-red-300", muted: "text-muted-fg" };

// A reason the person needs without hovering: it gets a line of its own.
const IN_SIGHT = new Set(["verify_failed"]);

const stamp = (at: number | null) => (at !== null ? fmt.time(at) : "");

export function RunFeed({ rows, onOpenTask, logShown = false, onHideLog }: { rows: readonly FeedRow[]; onOpenTask?: (taskId: string) => void; logShown?: boolean; onHideLog?: () => void }) {
  const t = useT();
  const [choice, choose] = useFold("feed");
  // The log takes the open list's place: the toggle says open only when it is.
  const open = choice === "open" && !logShown;
  const [revealed, setRevealed] = useState<ReadonlySet<string>>(new Set());
  if (rows.length === 0) return <p className="mt-1.5 px-1.5 py-0.5 text-muted-fg">{t("remote.run.output.empty")}</p>;

  // Failures and denials are summed up at the right, so the line tells what else happened last.
  const latest = [...rows].reverse().find((r) => r.kind !== "denied") ?? rows[rows.length - 1];
  const denied = deniedTasks(rows);
  const failed = failedTasks(rows);
  const Chevron = open ? ChevronDown : ChevronRight;
  const shown = rows.slice(-MAX_ROWS).reverse();
  const hidden = rows.length - shown.length;
  const reveal = (key: string) =>
    setRevealed((was) => {
      const next = new Set(was);
      if (!next.delete(key)) next.add(key);
      return next;
    });
  return (
    <>
      <button
        type="button"
        data-testid="run-feed-toggle"
        aria-expanded={open}
        onClick={() => {
          if (logShown) onHideLog?.();
          choose(open ? "folded" : "open");
        }}
        className="mt-1.5 flex w-full items-center gap-2 rounded px-1.5 py-0.5 text-left hover:bg-white/5"
      >
        <Chevron className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} aria-hidden />
        <span className="sr-only">{t("runfeed.feed")}</span>
        <span className="shrink-0 text-2xs tabular-nums text-muted-fg">{stamp(latest.at)}</span>
        {latest.tasks.length > 0 && (
          <span className="shrink-0 font-mono text-3xs text-fg/90">
            {latest.tasks[0]}
            {latest.tasks.length > 1 && ` +${latest.tasks.length - 1}`}
          </span>
        )}
        <span className={`min-w-0 truncate ${WORDS[latest.severity]}`}>{rowText(latest)}</span>
        {(failed > 0 || denied > 0) && (
          <span className="ml-auto flex min-w-0 gap-2 whitespace-nowrap text-2xs">
            {failed > 0 && <span className="truncate text-red-300" title={t("runfeed.failed_tasks", { count: failed })}>{t("runfeed.failed_tasks", { count: failed })}</span>}
            {denied > 0 && <span className="truncate text-amber-300" title={t("runfeed.denied_tasks", { count: denied })}>{t("runfeed.denied_tasks", { count: denied })}</span>}
          </span>
        )}
      </button>
      {open && (
        <ol aria-label={t("runfeed.feed")} className="mt-1 max-h-[min(12rem,15vh)] space-y-px overflow-y-auto">
          {shown.map((r, i) => {
            const tone = TONE[r.severity];
            const Icon = KIND_ICON[r.kind] ?? tone.icon;
            const extra = r.count > Math.max(r.tasks.length, 1) ? r.count : 0;
            // Counted from the oldest, so a new event does not move what is revealed.
            const key = `${rows.length - 1 - i}-${r.kind}`;
            const calls = r.calls;
            const unfolded = revealed.has(key);
            const own = IN_SIGHT.has(r.kind);
            return (
              <li key={key} title={r.kind === "denied" ? undefined : r.raw} className={`rounded px-1.5 py-0.5 leading-4 ${tone.row}`}>
                <div className="flex items-center gap-2">
                  <Icon className={`size-3.5 shrink-0 ${tone.fg}`} strokeWidth={1.75} aria-hidden />
                  <time className="w-9 shrink-0 text-2xs tabular-nums text-muted-fg" dateTime={r.at !== null ? new Date(r.at).toISOString() : undefined}>
                    {stamp(r.at)}
                  </time>
                  {r.tasks.length > 0 && (
                    <span className="flex shrink-0 gap-1">
                      {r.tasks.map((id) => (
                        <button
                          key={id}
                          type="button"
                          disabled={!onOpenTask}
                          onClick={() => onOpenTask?.(id)}
                          title={t("runfeed.open_task", { task: id })}
                          className="rounded border border-line-strong bg-card px-1 font-mono text-3xs leading-4 text-fg/90 enabled:hover:border-accent/60 enabled:hover:text-fg"
                        >
                          {id}
                        </button>
                      ))}
                    </span>
                  )}
                  <span className={`min-w-0 truncate ${WORDS[r.severity]}`}>{rowText(r)}</span>
                  {extra > 0 && <span className="shrink-0 text-2xs tabular-nums text-muted-fg">×{extra}</span>}
                  {calls && (
                    <button type="button" aria-expanded={unfolded} onClick={() => reveal(key)} className="shrink-0 text-2xs text-muted-fg underline hover:text-fg">
                      {t(unfolded ? "runfeed.hide_commands" : "runfeed.show_commands")}
                    </button>
                  )}
                  {!calls && !own && r.detail && (
                    <span className="min-w-0 flex-1 truncate font-mono text-3xs text-muted-fg" title={r.detail}>
                      {r.detail}
                    </span>
                  )}
                </div>
                {own && r.detail && (
                  <div className="line-clamp-2 pl-[3.75rem] font-mono text-3xs text-muted-fg" title={r.detail}>
                    {r.detail}
                  </div>
                )}
                {calls && unfolded && (
                  <div className="pl-[3.75rem]">
                    {"key" in r.text && r.text.key === "runfeed.denied_calls" && <p className="text-2xs text-muted-fg">{t("runfeed.denied")}</p>}
                    <ul>
                      {calls.map((c, n) => (
                        <li key={n} className="whitespace-pre-wrap break-all font-mono text-3xs text-muted-fg">
                          {c}
                        </li>
                      ))}
                    </ul>
                  </div>
                )}
              </li>
            );
          })}
          {hidden > 0 && <li className="px-1.5 py-0.5 text-2xs text-muted-fg">{t("runfeed.earlier", { count: hidden })}</li>}
        </ol>
      )}
    </>
  );
}
