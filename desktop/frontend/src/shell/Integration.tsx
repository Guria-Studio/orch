import { useCallback, useEffect, useRef, useState } from "react";
import { projectBase, type ProjectRef } from "../api";
import { copyOrSay } from "../clipboard";
import { useT } from "../i18n";
import "../i18n/integration";
import { readIntegration, type Work } from "../integration";

// The local work branch of a project that merges into one: what joined it and
// the commands that publish it, which the person runs. Nothing for a forge
// project. Titles and file names are agents' words: plain text only.

const button = "shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-2xs text-muted-fg hover:bg-white/8 hover:text-fg";

/** stamp changes when a task does: the branch is read again. */
export function IntegrationSection({ project, stamp = "" }: { project: ProjectRef; stamp?: string }) {
  const t = useT();
  const base = projectBase(project);
  const [work, setWork] = useState<Work | null>(null);
  const seq = useRef(0);
  const read = useCallback(async () => {
    const n = ++seq.current;
    const next = await readIntegration(base, (url) => fetch(url));
    if (n === seq.current) setWork(next);
  }, [base]);
  useEffect(() => void read(), [read, stamp]);

  if (!work || work.kind === "absent") return null;
  if (work.kind === "error") {
    return (
      <div className="flex flex-wrap items-center gap-2 text-xs">
        <p role="alert" className="break-words text-red-300 select-text">
          {t("delivery.work.error", { error: work.error })}
        </p>
        <button type="button" onClick={() => void read()} className={button}>
          {t("common.retry")}
        </button>
      </div>
    );
  }
  const d = work.data;
  const title = t("delivery.work.title", { branch: d.base, base: d.pr_base });
  const commands = [
    { cmd: d.push_cmd, label: t("common.copy") },
    { cmd: d.pr_cmd, label: t("delivery.work.copy_pr") },
  ].filter((c) => c.cmd);
  return (
    <section aria-label={title} className="space-y-2 rounded-lg border border-line px-3 py-2 text-xs select-text">
      <h3 className="text-[13px] font-semibold break-words">{title}</h3>
      {d.checked_out_dirty && (
        <p role="alert" className="text-amber-300">
          {t("delivery.work.dirty")}
        </p>
      )}
      {work.kind === "empty" ? (
        <p className="text-muted-fg">{t("delivery.work.empty")}</p>
      ) : (
        <>
          <p className="text-2xs text-muted-fg tabular-nums">
            {t("delivery.work.commits", { count: d.ahead })} · {t("delivery.work.files", { count: d.files.length })}
          </p>
          <ul>
            {d.tasks.map((x) => (
              <li key={x.id} className="truncate" title={x.title}>
                <span className="mr-2 font-mono text-2xs text-muted-fg">{x.id}</span>
                {x.title}
              </li>
            ))}
          </ul>
          <ul className="max-h-32 overflow-y-auto font-mono text-2xs text-muted-fg">
            {d.files.map((f) => (
              <li key={f} className="break-all">
                {f}
              </li>
            ))}
          </ul>
          {commands.map((c) => (
            <div key={c.cmd} className="flex flex-wrap items-center gap-2">
              <code className="min-w-0 flex-1 basis-52 rounded border border-line bg-bg px-2 py-1 font-mono text-2xs break-all">{c.cmd}</code>
              <button type="button" onClick={() => void copyOrSay(c.cmd)} className={button}>
                {c.label}
              </button>
            </div>
          ))}
        </>
      )}
    </section>
  );
}
