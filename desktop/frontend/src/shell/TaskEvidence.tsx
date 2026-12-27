import { lazy, Suspense, useEffect, useState, type ComponentType } from "react";
import { Play, ShieldCheck } from "lucide-react";
import { projectBase, type ProjectRef } from "../api";
import { fmt, useT, type MessageKey } from "../i18n";
import { UnreadFiles } from "./UnreadFiles";
import { errorText } from "../taskApi";
import { fileURL, findingCounts, kindOf, readEvidence, suiteKey, traceCommand, type Artifact, type E2ERun, type Evidence, type JudgeOpinion } from "../testRuns";

// A task's evidence block (web/src/components/TaskEvidence.tsx) and what it
// shares with the Quality page's Tests view (TestsView.tsx): the project read,
// the artifacts and their viewer. Apart from TestsView because TaskPage loads
// with the app and the Quality page does not: importing TaskEvidence must not
// pull the Tests view into the main bundle.

export const note = "text-xs text-muted-fg";

// A chunk that does not load leaves the evidence without the opinion.
const TaskJudge = lazy<ComponentType<{ judge: JudgeOpinion }>>(() => import("./TaskJudge").catch(() => ({ default: () => null })));

// One of the project's dashboard reads, re-read every `every` ms (0: read
// once); a failed read keeps what the view had and says why. As Delivery.tsx's.
export function useProjectJSON<T>(project: ProjectRef, path: string, every: number): { data: T | null; error: string } {
  const base = projectBase(project); // /r/<sid>/p/<id> for a project on a server
  const [state, setState] = useState<{ data: T | null; error: string }>({ data: null, error: "" });
  useEffect(() => {
    let live = true;
    setState({ data: null, error: "" });
    const read = async () => {
      try {
        const res = await fetch(`${base}/api/${path}`);
        const text = await res.text();
        if (!live) return;
        if (res.ok) return setState({ data: JSON.parse(text) as T, error: "" });
        let detail = text;
        try {
          detail = (JSON.parse(text) as { detail?: string }).detail || text;
        } catch {
          // not JSON: the text is the detail
        }
        setState((s) => ({ ...s, error: detail || String(res.status) }));
      } catch (err) {
        if (live) setState((s) => ({ ...s, error: errorText(err) }));
      }
    };
    void read();
    const timer = every > 0 ? window.setInterval(read, every) : 0;
    return () => {
      live = false;
      window.clearInterval(timer);
    };
  }, [base, path, every]);
  return state;
}

// What a test left: each image a thumbnail and each video a link, both opening
// in the viewer; each trace the command that opens it.
export function Artifacts({ project, run, items, title }: { project: ProjectRef; run: Pick<E2ERun, "run_id" | "task_id" | "attempt">; items: Artifact[]; title: string }) {
  const t = useT();
  const [viewing, setViewing] = useState<Artifact | null>(null);
  const [copied, setCopied] = useState("");
  if (items.length === 0) return null;
  const url = (a: Artifact) => fileURL(project, run, a.path);
  const images = items.filter((a) => a.kind === "image");
  const copy = async (a: Artifact) => {
    try {
      await navigator.clipboard.writeText(traceCommand(a.source));
      setCopied(a.path);
      window.setTimeout(() => setCopied(""), 1500);
    } catch {
      // the command is on screen to copy by hand
    }
  };
  return (
    <div className="space-y-2">
      {images.length > 0 && (
        <div className="flex flex-wrap gap-2">
          {images.map((a) => (
            <button key={a.path} type="button" title={t("tests.screenshot")} onClick={() => setViewing(a)} className="cursor-zoom-in overflow-hidden rounded-md border border-line-strong hover:border-accent/60">
              <img src={url(a)} alt={`${t("tests.screenshot")}: ${title}`} loading="lazy" className="h-24 w-40 object-cover object-top" />
            </button>
          ))}
        </div>
      )}
      {items.map((a) =>
        a.kind === "video" ? (
          <button key={a.path} type="button" onClick={() => setViewing(a)} className="flex items-center gap-1.5 text-xs text-accent-soft hover:underline">
            <Play className="size-3.5" /> {t("tests.video")}
          </button>
        ) : a.kind === "trace" ? (
          <p key={a.path} className="flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-fg">
            <span className="text-fg">{t("tests.trace")}</span>
            {a.source && (
              <>
                {t("tests.trace_hint")} <code className="font-mono break-all text-fg">{traceCommand(a.source)}</code>
                <button type="button" onClick={() => void copy(a)} className="rounded border border-line-strong px-1.5 py-0.5 text-2xs hover:bg-white/10 hover:text-fg">
                  {copied === a.path ? t("common.copied") : t("tests.copy_command")}
                </button>
              </>
            )}
          </p>
        ) : null,
      )}
      {viewing && <Viewer src={url(viewing)} kind={viewing.kind} label={`${t(viewing.kind === "video" ? "tests.video" : "tests.screenshot")}: ${title}`} onClose={() => setViewing(null)} />}
    </div>
  );
}

// An image or a video over the window, as large as it fits; a click outside
// it, or Escape, closes it.
function Viewer({ src, kind, label, onClose }: { src: string; kind: Artifact["kind"]; label: string; onClose: () => void }) {
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose]);
  const fit = "max-h-full max-w-full rounded-md border border-line-strong shadow-2xl shadow-black/60";
  return (
    <div role="dialog" aria-modal="true" aria-label={label} className="fixed inset-0 z-50 flex cursor-zoom-out items-center justify-center bg-black/80 p-8" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      {kind === "video" ? <video src={src} controls autoPlay className={`${fit} cursor-auto`} /> : <img src={src} alt={label} onClick={onClose} className={`${fit} object-contain`} />}
    </div>
  );
}

// ---- A task's evidence ----

const VERDICT: Record<Evidence["verdict"], MessageKey> = {
  passed: "evidence.verdict.passed",
  failed: "evidence.verdict.failed",
  review_unavailable: "evidence.verdict.review_unavailable",
};

// What orch's local verify proved about the task's pushed attempt (#520): the
// checks it ran, what the app served, the review, the change in numbers and the
// E2E run with the walk-throughs of the tests tagged @evidence. Nothing when
// the task has no evidence (a 404), or while it cannot be read.
export function TaskEvidence({ project, taskId }: { project: ProjectRef; taskId: string }) {
  const t = useT();
  // A new attempt's verify rewrites it.
  const read = useProjectJSON<unknown>(project, `tests/evidence/${encodeURIComponent(taskId)}`, 30_000);
  const data = readEvidence(read.data);
  if (!data) return null;
  const probes = data.probes ?? [];
  const review = data.review;
  const counts = review ? findingCounts(review) : undefined;
  const e2e = data.e2e;
  const suite = suiteKey(e2e?.suite);
  return (
    <section aria-labelledby="task-evidence" className="space-y-3 rounded-[10px] border border-line-strong px-4 py-3">
      <h2 id="task-evidence" className="flex items-center gap-1.5 text-xs font-medium text-muted-fg">
        <ShieldCheck className="size-3.5" aria-hidden /> {t("evidence.title")}
      </h2>
      <p className="text-sm font-medium">
        <span className={data.verdict === "failed" ? "text-red-400" : data.verdict === "passed" ? "text-emerald-400" : "text-amber-300"}>{t(VERDICT[data.verdict] ?? "evidence.verdict.failed")}</span>
        {" · "}
        {t("tests.attempt", { n: data.attempt })}
        {data.head_sha && <span className="font-mono"> · {data.head_sha.slice(0, 7)}</span>}
      </p>
      {data.checks.length > 0 && (
        <ul className="space-y-1 text-xs">
          {data.checks.map((c, i) => (
            <li key={i} className="flex gap-2">
              <span className="w-16 shrink-0 text-muted-fg">{c.kind ?? ""}</span>
              <code className="min-w-0 flex-1 truncate font-mono" title={c.command}>{c.command}</code>
              <span className="shrink-0 text-muted-fg tabular-nums">{fmt.unit(Math.round(c.duration_s * 10) / 10, "second")}</span>
            </li>
          ))}
        </ul>
      )}
      {probes.length > 0 && (
        <ul className="space-y-0.5 text-xs">
          {probes.map((p, i) => (
            <li key={i} className={p.ok ? "" : "text-red-400"}>
              <code className="font-mono">
                GET {p.path} → {p.status || "—"}
              </code>
              {p.detail ? ` · ${p.detail}` : ""}
            </li>
          ))}
        </ul>
      )}
      {data.scope_unchecked && <p className={`${note} break-words`}>{data.scope_unchecked}</p>}
      {review && counts && (
        <p className="text-xs">
          {review.unavailable
            ? t("evidence.not_reviewed", { reason: review.unavailable })
            : `${t("evidence.reviewed_by", { reviewer: review.reviewer ?? "?" })}: ${counts.blocking > 0 ? t("evidence.blocking", { count: counts.blocking }) : t("evidence.no_blocking")}${
                counts.minor > 0 ? ` · ${t("evidence.minor", { count: counts.minor })}` : ""
              }`}
        </p>
      )}
      {review?.review_fallback && <p className={`${note} break-words`}>{t("delivery.fallback", { reason: review.review_fallback })}</p>}
      {review && <UnreadFiles notRead={review.not_read} second={review.second_reviewer} />}
      {data.judge && (
        <Suspense fallback={null}>
          <TaskJudge judge={data.judge} />
        </Suspense>
      )}
      {data.diff && <p className={note}>{t("evidence.diff", { files: data.diff.files, insertions: data.diff.insertions, deletions: data.diff.deletions })}</p>}
      {e2e && (
        <div className="space-y-2">
          <p className="text-xs">
            E2E: {suite && `${t(suite)} · `}
            {t("tests.passed_count", { count: e2e.passed })} · {t("tests.failed_count", { count: e2e.failed })}
          </p>
          {(e2e.walkthroughs ?? []).map((w, i) => {
            const steps = w.steps ?? [];
            const media: Artifact[] = [w.screenshot, w.video].flatMap((path) => {
              const kind = path ? kindOf(path) : undefined;
              return path && kind ? [{ kind, name: kind, path, source: "" }] : [];
            });
            return (
              <div key={i} className="space-y-1.5">
                <p className="text-xs font-medium">{w.title}</p>
                {steps.length > 0 && (
                  <ol className="list-decimal pl-5 text-xs text-fg/85">
                    {steps.map((s, j) => (
                      <li key={j}>{s}</li>
                    ))}
                  </ol>
                )}
                <Artifacts project={project} run={data} items={media} title={w.title} />
              </div>
            );
          })}
        </div>
      )}
    </section>
  );
}
