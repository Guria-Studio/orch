import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from "react";
import { AlertTriangle, FolderSearch, Link2, RefreshCw, Search, TerminalSquare } from "lucide-react";
import { Skills } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { InstallResult, Inspection, SkillList, SkillRow } from "../models";
import { t as tr, useT } from "../i18n";
import { toast, toastError, toasts } from "../toasts";
import { useLatest, useOnReturn } from "../reread";
import { countBySource, filterSkills, formatSize, installMessage, SOURCES, stateLabel, type SourceFilter } from "./skillsFilter";

const errorText = (err: unknown) => String((err as Error)?.message ?? err);
const TARGETS = ["claude", "codex"] as const;

const STATE_CLASS: Record<string, string> = {
  current: "border-emerald-500/40 text-emerald-400",
  missing: "border-line-strong text-muted-fg",
  different: "border-yellow-500/40 text-yellow-400",
};
const chip = "rounded-full border px-2 py-0.5 text-[11px] leading-none";

// The skills the agents can use: orch's own, and what is installed for Claude,
// Codex and the shared ~/.agents. A skill is added from a LOCAL folder, after
// it has been inspected; nothing is fetched or run. A listing that fails, or
// a source that could not be read, is a toast.
export function SkillsView() {
  const t = useT();
  const [list, setList] = useState<SkillList | null>(null);
  const [failed, setFailed] = useState(false);
  const [source, setSource] = useState<SourceFilter>("all");
  const [query, setQuery] = useState("");

  const latest = useLatest();
  const warned = useRef(new Set<string>());
  // quiet: a read nobody asked for. Its failure leaves the list and says
  // nothing, and a warning already said is not said again.
  const load = useCallback(
    (quiet = false) => {
      if (!quiet) setFailed(false);
      const take = latest.ask();
      return Skills.List().then(
        (l) => {
          if (!take()) return;
          setList(l);
          setFailed(false);
          for (const w of l.warnings ?? []) {
            const text = tr("skills.read_failed", { source: w.source, message: w.message });
            if (!quiet || !warned.current.has(text)) toasts.push({ kind: "warning", text });
            warned.current.add(text);
          }
        },
        (err) => {
          if (!quiet) (setFailed(true), toastError(err));
        },
      );
    },
    [latest],
  );
  useEffect(() => void load(), [load]);
  useOnReturn(() => void load(true));

  const rows = list?.skills ?? [];
  const counts = useMemo(() => countBySource(rows), [rows]);
  const shown = useMemo(() => filterSkills(rows, source, query), [rows, source, query]);

  return (
    <div className="h-full overflow-y-auto">
      <div className="mx-auto flex max-w-4xl flex-col gap-5 p-6">
        <header className="flex items-center justify-between">
          <div>
            <h1 className="text-base font-semibold">{t("skills.title")}</h1>
            <p className="text-xs text-muted-fg">{t("skills.subtitle")}</p>
          </div>
          <button type="button" onClick={() => void load()} aria-label={t("skills.reload")} title={t("skills.reload")} className="flex size-7 items-center justify-center rounded-md text-muted-fg hover:bg-white/10 hover:text-fg">
            <RefreshCw className="size-4" />
          </button>
        </header>

        <AddSkill onInstalled={() => void load()} />

        <section className="flex flex-col gap-3">
          <div className="flex flex-wrap items-center gap-2">
            {(["all", ...SOURCES] as SourceFilter[]).map((s) => (
              <button
                key={s}
                type="button"
                aria-pressed={source === s}
                onClick={() => setSource(s)}
                className={`${chip} ${source === s ? "border-accent/60 bg-accent/10 text-accent-soft" : "border-line-strong text-fg/80 hover:bg-muted"}`}
              >
                {s === "all" ? t("skills.all") : s} <span className="text-muted-fg">{counts[s]}</span>
              </button>
            ))}
            <label className="relative ml-auto">
              <Search className="pointer-events-none absolute top-1/2 left-2 size-3.5 -translate-y-1/2 text-muted-fg" />
              <input
                value={query}
                onChange={(e) => setQuery(e.target.value)}
                placeholder={t("skills.search")}
                aria-label={t("skills.search")}
                className="h-7 w-56 rounded-md border border-line-strong bg-bg pr-2 pl-7 text-xs outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60"
              />
            </label>
          </div>

          {!list && !failed && <p className="text-sm text-muted-fg">{t("common.loading")}</p>}
          {list && shown.length === 0 && <p className="text-sm text-muted-fg">{rows.length === 0 ? t("skills.none_yet") : t("skills.no_match")}</p>}
          {shown.length > 0 && (
            <ul className="divide-y divide-line rounded-lg border border-line">
              {shown.map((r) => (
                <Row key={`${r.source}:${r.name}`} row={r} />
              ))}
            </ul>
          )}
        </section>
      </div>
    </div>
  );
}

function Row({ row }: { row: SkillRow }) {
  const t = useT();
  return (
    <li className="flex flex-col gap-1 px-3 py-2.5">
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-mono text-[13px] font-medium">{row.name}</span>
        <span className={`${chip} border-line-strong text-muted-fg`}>{row.source}</span>
        {row.symlink && (
          <span className={`${chip} flex items-center gap-1 border-line-strong text-muted-fg`} title={t("skills.symlink_title")}>
            <Link2 className="size-3" /> {t("skills.symlink")}
          </span>
        )}
        {row.targets?.map((tg) => (
          <span key={tg.target} title={tg.path} className={`${chip} ${STATE_CLASS[tg.state] ?? STATE_CLASS.missing}`}>
            {tg.target}: {stateLabel(tg.state)}
          </span>
        ))}
      </div>
      {row.problem && <p className="text-xs text-yellow-400 select-text">{row.problem}</p>}
      {row.description && <p className="text-xs text-fg/80 select-text">{row.description}</p>}
      {row.path && <p className="truncate font-mono text-[11px] text-muted-fg select-text">{row.path}</p>}
    </li>
  );
}

// "Add skill": a local folder is inspected, never installed by that. Each
// target has its own button, and only after the inspection is shown. A path
// that cannot be inspected is said under its field, to correct it; an install
// says how it went in a toast, unless it needs the overwrite question, which
// stays here with its button.
function AddSkill({ onInstalled }: { onInstalled: () => void }) {
  const t = useT();
  const [path, setPath] = useState("");
  const [inspection, setInspection] = useState<Inspection | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [result, setResult] = useState<InstallResult | null>(null);

  const edit = (v: string) => {
    setPath(v);
    setInspection(null); // an inspection is of the path it was made for
    setResult(null);
    setError("");
  };
  const inspect = async (e: FormEvent) => {
    e.preventDefault();
    if (!path.trim()) return;
    setBusy(true);
    setError("");
    setResult(null);
    setInspection(null);
    try {
      setInspection(await Skills.Inspect(path.trim()));
    } catch (err) {
      setError(errorText(err));
    } finally {
      setBusy(false);
    }
  };
  const install = async (target: string, force: boolean) => {
    if (!inspection) return;
    setBusy(true);
    setError("");
    try {
      const res = await Skills.Install(inspection.token, inspection.src, target, force);
      const ok = res.state === "installed" || res.state === "updated" || res.state === "unchanged";
      setResult(ok ? null : res);
      if (ok) {
        toast("success", installMessage(res));
        if (res.skipped?.length) toast("info", tr("skills.result.skipped", { names: res.skipped.join(", ") }));
      }
      if (res.state === "installed" || res.state === "updated") onInstalled();
    } catch (err) {
      toastError(err);
    } finally {
      setBusy(false);
    }
  };

  return (
    <section className="flex flex-col gap-3 rounded-lg border border-line p-4">
      <h2 className="text-sm font-medium">{t("skills.add.title")}</h2>
      <p className="flex items-center gap-2 text-xs text-yellow-400">
        <AlertTriangle className="size-3.5 shrink-0" /> {t("skills.add.warning")}
      </p>
      <form onSubmit={inspect} className="flex gap-2">
        <input
          value={path}
          onChange={(e) => edit(e.target.value)}
          placeholder={t("skills.add.placeholder")}
          aria-label={t("skills.add.path_label")}
          aria-invalid={error ? true : undefined}
          aria-describedby={error ? "skills-add-path-error" : undefined}
          spellCheck={false}
          className="h-8 min-w-0 flex-1 rounded-md border border-line-strong bg-bg px-2.5 font-mono text-xs outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60"
        />
        <button type="submit" disabled={busy || !path.trim()} className="flex h-8 items-center gap-1.5 rounded-md border border-line-strong px-3 text-xs hover:bg-muted disabled:opacity-40">
          <FolderSearch className="size-3.5" /> {t("skills.add.inspect")}
        </button>
      </form>
      {error && (
        <p id="skills-add-path-error" role="alert" className="text-xs text-red-400 select-text">
          {error}
        </p>
      )}
      {inspection && (

        <InspectionPanel
          inspection={inspection}
          busy={busy}
          result={result}
          onInstall={(target) => void install(target, false)}
          onForce={(target) => void install(target, true)}
        />
      )}
    </section>
  );
}

function InspectionPanel({ inspection: i, busy, result, onInstall, onForce }: { inspection: Inspection; busy: boolean; result: InstallResult | null; onInstall: (t: string) => void; onForce: (t: string) => void }) {
  const t = useT();
  const fm = Object.entries(i.frontmatter ?? {});
  return (
    <div className="flex flex-col gap-3 border-t border-line pt-3">
      <div>
        <p className="font-mono text-[13px] font-medium">{i.name || t("skills.inspect.no_name")}</p>
        {i.description && <p className="text-xs text-fg/80 select-text">{i.description}</p>}
        <p className="mt-1 text-[11px] text-muted-fg">
          {t("common.files", { count: i.fileCount })} · {formatSize(i.totalSize)} · {t("skills.inspect.from")} <span className="font-mono select-text">{i.src}</span>
        </p>
      </div>

      {i.warnings?.map((w) => (
        <p key={w} className="flex items-start gap-2 rounded-md border border-yellow-500/30 px-3 py-2 text-xs text-yellow-400 select-text">
          <AlertTriangle className="mt-0.5 size-3.5 shrink-0" /> {w}
        </p>
      ))}

      <details open className="rounded-md border border-line">
        <summary className="cursor-pointer px-3 py-1.5 text-xs font-medium">{t("skills.inspect.files", { count: i.files?.length ?? 0 })}</summary>
        <ul className="divide-y divide-line border-t border-line">
          {i.files?.map((f) => (
            <li key={f.path} className="flex flex-wrap items-center gap-2 px-3 py-1 text-xs">
              <span className="font-mono select-text">{f.path}</span>
              {f.symlink && <span className={`${chip} border-yellow-500/40 text-yellow-400`}>{t("skills.file.symlink", { target: f.link || "?" })}</span>}
              {f.special && <span className={`${chip} border-yellow-500/40 text-yellow-400`}>{t("skills.file.special")}</span>}
              {f.ignored && <span className={`${chip} border-line-strong text-muted-fg`}>{t("skills.file.ignored")}</span>}
              {f.executable && (
                <span className={`${chip} flex items-center gap-1 border-red-500/40 text-red-400`}>
                  <TerminalSquare className="size-3" /> {t("skills.file.executable")}
                </span>
              )}
              {f.script && !f.executable && <span className={`${chip} border-yellow-500/40 text-yellow-400`}>{t("skills.file.script")}</span>}
              <span className="ml-auto text-muted-fg">{f.symlink || f.special || f.ignored ? "" : formatSize(f.size)}</span>
            </li>
          ))}
        </ul>
      </details>

      {fm.length > 0 && (
        <details className="rounded-md border border-line">
          <summary className="cursor-pointer px-3 py-1.5 text-xs font-medium">{t("skills.inspect.frontmatter")}</summary>
          <dl className="divide-y divide-line border-t border-line">
            {fm.map(([k, v]) => (
              <div key={k} className="grid grid-cols-[8rem_minmax(0,1fr)] gap-3 px-3 py-1 text-xs">
                <dt className="font-mono text-muted-fg">{k}</dt>
                <dd className="break-words select-text">{v}</dd>
              </div>
            ))}
          </dl>
        </details>
      )}

      <details className="rounded-md border border-line">
        <summary className="cursor-pointer px-3 py-1.5 text-xs font-medium">{i.previewTruncated ? t("skills.inspect.content_truncated") : t("skills.inspect.content")}</summary>
        <pre className="max-h-72 overflow-auto border-t border-line p-3 font-mono text-[11px] whitespace-pre-wrap select-text">{i.preview}</pre>
      </details>

      <div className="flex flex-wrap items-center gap-2">
        {TARGETS.map((target) => (
          <button key={target} type="button" disabled={busy || !i.name} onClick={() => onInstall(target)} className="h-8 rounded-md border border-accent/60 px-3 text-xs text-accent-soft hover:bg-accent/10 disabled:opacity-40">
            {t("skills.install", { target })}
          </button>
        ))}
      </div>

      {result && <ResultLine result={result} busy={busy} onForce={onForce} />}
    </div>
  );
}

function ResultLine({ result: r, busy, onForce }: { result: InstallResult; busy: boolean; onForce: (t: string) => void }) {
  const t = useT();
  const ok = r.state === "installed" || r.state === "updated" || r.state === "unchanged";
  return (
    <div className="flex flex-col gap-2 text-xs select-text">
      <p className={ok ? "text-emerald-400" : "text-yellow-400"}>{installMessage(r)}</p>
      {(r.skipped?.length ?? 0) > 0 && <p className="text-muted-fg">{t("skills.result.skipped", { names: (r.skipped ?? []).join(", ") })}</p>}
      {!ok && (
        <button type="button" disabled={busy} onClick={() => onForce(r.target)} className="h-8 self-start rounded-md border border-red-500/50 px-3 text-red-400 hover:bg-red-500/10 disabled:opacity-40">
          {t("skills.result.overwrite", { target: r.target })}
        </button>
      )}
    </div>
  );
}
