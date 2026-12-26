import {
  AlertTriangle,
  ArchiveRestore,
  BookOpen,
  CheckCircle2,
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
import { fmt, useT } from "../i18n";
import { rowText, type FeedRow, type Severity } from "../runFeed";

// The run panel's activity feed (runFeed.ts builds the rows): newest first,
// an icon and colour by severity, the time, each task a chip that opens it,
// the row's words and its detail. A long run keeps its newest MAX_ROWS rows
// in the DOM; the rest are in the log ("View log").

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

export function RunFeed({ rows, onOpenTask }: { rows: readonly FeedRow[]; onOpenTask?: (taskId: string) => void }) {
  const t = useT();
  const shown = rows.slice(-MAX_ROWS).reverse();
  const hidden = rows.length - shown.length;
  return (
    <ol aria-label={t("runfeed.feed")} className="mt-1.5 max-h-48 space-y-px overflow-y-auto">
      {shown.length === 0 && <li className="py-1 text-muted-fg">{t("remote.run.output.empty")}</li>}
      {shown.map((r, i) => {
        const tone = TONE[r.severity];
        const Icon = KIND_ICON[r.kind] ?? tone.icon;
        const extra = r.count > Math.max(r.tasks.length, 1) ? r.count : 0;
        return (
          <li key={`${r.at ?? ""}-${r.kind}-${i}`} title={r.raw} className={`flex items-start gap-2 rounded px-1.5 py-0.5 ${tone.row}`}>
            <Icon className={`mt-px size-3.5 shrink-0 ${tone.fg}`} strokeWidth={1.75} aria-hidden />
            <time className="w-9 shrink-0 text-2xs leading-4 tabular-nums text-muted-fg" dateTime={r.at !== null ? new Date(r.at).toISOString() : undefined}>
              {r.at !== null ? fmt.time(r.at) : ""}
            </time>
            <div className="min-w-0 flex-1 leading-4">
              <div className="flex flex-wrap items-center gap-x-1.5 gap-y-0.5">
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
                <span className={r.severity === "muted" ? "text-muted-fg" : r.severity === "err" ? "text-red-300" : r.severity === "warn" ? "text-yellow-200" : ""}>{rowText(r)}</span>
                {extra > 0 && <span className="text-2xs tabular-nums text-muted-fg">×{extra}</span>}
              </div>
              {r.detail && (
                <div className="truncate font-mono text-3xs text-muted-fg" title={r.detail}>
                  {r.detail}
                </div>
              )}
            </div>
          </li>
        );
      })}
      {hidden > 0 && <li className="px-1.5 py-0.5 text-2xs text-muted-fg">{t("runfeed.earlier", { count: hidden })}</li>}
    </ol>
  );
}
