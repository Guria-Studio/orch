import { useEffect, useRef, useState } from "react";
import { fmt, useT, type MessageKey } from "../i18n";
import "../i18n/runfeed";
import "../i18n/perms";
import { notAsked, problemText, readReview, runOptions, type Review, type RunOptions } from "../nextRun";

// The sheet *Start run* opens in the run panel: what the run would dispatch,
// cost and take, each provider's quota, and what would stop it. It only warns:
// Start is never blocked, not even by a failed read.

const WINDOWS: Record<string, MessageKey> = { five_hour: "statusbar.quota.five_hour", seven_day: "statusbar.quota.week" };
const LEVELS = new Set(["none", "low", "medium", "high"]);

type Props = {
  base: string;
  onStart: (options: RunOptions) => void;
  onCancel: () => void;
  /** Opens the project's permissions (perms/PreRun.tsx). */
  onPermissions?: () => void;
  /** The rules the permissions card will ask about after Start: not said here too. */
  asked?: () => Promise<readonly string[]>;
};

export default function RunReview({ base, onStart, onCancel, onPermissions, asked }: Props) {
  const t = useT();
  const [small, setSmall] = useState(false);
  const [hours, setHours] = useState("");
  const [review, setReview] = useState<Review | null>(null);

  useEffect(() => {
    let stale = false;
    setReview(null);
    // The review never waits for what the permissions card will ask: until
    // that is read, and when it cannot be, nothing is asked.
    let read: Review | null = null;
    let rules: readonly string[] = [];
    const show = () => !stale && read && setReview({ ...read, problems: notAsked(read.problems, rules) });
    void readReview(base, small).then((r) => {
      read = r;
      show();
    });
    void asked?.().then(
      (r) => {
        rules = r;
        show();
      },
      () => {},
    );
    return () => {
      stale = true;
    };
    // asked is a new function at each render and reads the same project.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [base, small]);

  const startRef = useRef<HTMLButtonElement>(null);
  useEffect(() => startRef.current?.focus(), []);

  const e = review?.estimate;
  const btn = "rounded border border-line-strong px-2 py-0.5 hover:bg-white/8";
  return (
    <div
      role="dialog"
      aria-labelledby="run-review-title"
      onKeyDown={(ev) => ev.key === "Escape" && onCancel()}
      className="mt-2 flex flex-col gap-1.5 rounded border border-accent/60 bg-accent/10 px-3 py-2 tabular-nums"
    >
      <h4 id="run-review-title" className="font-medium">
        {t("runfeed.pre.title")}
      </h4>
      {!review && <p className="text-muted-fg">{t("runfeed.pre.loading")}</p>}
      {e &&
        (e.tasks.length === 0 ? (
          <p>{t("show.estimate.nothing")}</p>
        ) : (
          <p className="flex flex-wrap gap-x-3">
            <span>{t("show.estimate.tasks", { count: e.tasks.length })}</span>
            <span>
              {t("show.estimate.cost")} ≈ {fmt.usd(e.cost_usd)}
            </span>
            <span>
              {t("show.estimate.wall")} ≈ {fmt.duration(e.wall_s * 1000)}
            </span>
            {LEVELS.has(e.confidence) && (
              <span className="text-muted-fg">{t("show.estimate.confidence", { level: t(`show.estimate.confidence.${e.confidence}` as MessageKey) })}</span>
            )}
          </p>
        ))}
      {review?.quota.map((q) => (
        <p key={q.backend} className="flex flex-wrap gap-x-2 text-muted-fg">
          <span>{q.backend}</span>
          {(q.windows ?? []).map((w) => (
            <span key={w.window}>
              {WINDOWS[w.window] ? t(WINDOWS[w.window]) : w.window} {Math.round(w.utilization * 100)}%
            </span>
          ))}
        </p>
      ))}
      {review?.problems.map((p, i) => (
        <p key={i} className="break-words text-yellow-400">
          {problemText(p, t)}
        </p>
      ))}
      {onPermissions && review?.problems.some((p) => p.code === "claude_commands_missing" || p.code === "claude_commands_manual") && (
        <button type="button" onClick={onPermissions} className="self-start text-left text-sky-300 underline underline-offset-2 hover:text-sky-200">
          {t("perms.optional.title")}
        </button>
      )}
      {review?.error && (
        <p role="alert" className="break-words text-red-400">
          {t("runfeed.pre.error", { error: review.error })}
        </p>
      )}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
        <label className="flex items-center gap-1.5">
          <input type="checkbox" checked={small} onChange={(ev) => setSmall(ev.target.checked)} />
          {t("runfeed.pre.small")}
        </label>
        <label className="flex items-center gap-1.5">
          {t("runfeed.pre.stop_after")}
          <input type="number" min="0" step="0.5" value={hours} onChange={(ev) => setHours(ev.target.value)} className="w-16 rounded border border-line-strong bg-card px-1" />
        </label>
        <span className="ml-auto flex gap-1">
          <button ref={startRef} type="button" className={`${btn} border-accent`} onClick={() => onStart(runOptions(small, hours))}>
            {t("show.run.confirm_start")}
          </button>
          <button type="button" className={btn} onClick={onCancel}>
            {t("show.run.confirm_cancel")}
          </button>
        </span>
      </div>
    </div>
  );
}
