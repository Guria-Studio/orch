import { useCallback, useEffect, useRef, useState, lazy, Suspense } from "react";
import { AlertTriangle, ExternalLink, FilePen, Radio, RotateCw, Square, X } from "lucide-react";
import { Browser, Tunnels } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Listener } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { projectBase, type ProjectTasks } from "../api";
import { errorText } from "../coded";
import { relInRoot } from "../composer";
import { parseRoot, placeText } from "../hosts";
import { t as tr, useT, type MessageKey } from "../i18n";
import { toastError } from "../toasts";
import { changedValues, configValues, editedSections, fieldKind, MASKED, type Effective } from "../projectConfig";
import { postJSON } from "../taskApi";
import { sharedPort } from "../shares";
import { RouteList } from "./RouteList";
import { ShareDialog, SharingStrip, useShares, type ShareDialogState } from "./Shares";

const ApprovedSettings = lazy(() => import("./perms/ApprovedSettings"));

// Two views of the folder itself: its local servers (the status bar's Ports
// button and its dialog: open one in a browser tab, share it through a
// Cloudflare quick tunnel, or stop it) and the right panel's Settings tab (the
// project's orch configuration).

// The status bar's Ports button: how many servers started from the folder are
// listening, re-read every 15 s (every 3 s while its dialog is open, so one
// started or stopped shows at once), with a red dot while one is shared. What
// fails is a toast; a read that keeps failing the same way says so once.
export function PortsButton({ root, onOpenURL }: { root: string; onOpenURL: (url: string) => void }) {
  const t = useT();
  const [servers, setServers] = useState<Listener[]>([]);
  const lastFailure = useRef("");
  const [open, setOpen] = useState(false);
  const { shares, refresh: refreshShares } = useShares();
  const [dialog, setDialog] = useState<ShareDialogState | null>(null);
  const [stopping, setStopping] = useState(0); // the port whose Stop waits for its confirmation

  const load = useCallback(async () => {
    try {
      setServers(((await Browser.Listening(root)) ?? []).filter((s) => s.matched));
      lastFailure.current = "";
    } catch (err) {
      const text = errorText(err);
      if (text !== lastFailure.current) toastError(err);
      lastFailure.current = text;
    }
  }, [root]);
  useEffect(() => {
    setServers([]);
    setStopping(0);
  }, [root]);
  useEffect(() => {
    void load();
    const timer = window.setInterval(() => void load(), open ? 3_000 : 15_000);
    return () => window.clearInterval(timer);
  }, [load, open]);
  useEffect(() => {
    if (!open) return;
    const onKey = (e: KeyboardEvent) => e.key === "Escape" && !dialog && setOpen(false);
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [open, dialog]);

  const stopShare = (id: string) => {
    Tunnels.Stop(id)
      .catch((err) => toastError(err))
      .finally(() => void refreshShares());
  };
  // Nothing is exposed here: the backend says what would happen and hands a
  // one-time token, and only the dialog's confirm button uses it.
  const share = async (port: number) => {
    try {
      const cap = await Tunnels.Capability();
      if (!cap.available) return setDialog({ kind: "install", cap });
      setDialog({ kind: "confirm", facts: await Tunnels.PrepareShare(root, port) });
    } catch (err) {
      toastError(err);
    }
  };
  // Stop is the process's own SIGTERM; the Go side refuses a port that is not
  // one of this folder's servers.
  const stop = async (port: number) => {
    setStopping(0);
    try {
      await Browser.StopServer(root, port);
      window.setTimeout(() => void load(), 400);
    } catch (err) {
      toastError(err);
    }
  };

  const sharing = servers.some((s) => sharedPort(shares, s.port));
  const action = "flex h-6 items-center gap-1 rounded border border-line-strong px-2 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg";
  return (
    <>
      <button type="button" title={t("shell.ports.tooltip")} aria-haspopup="dialog" onClick={() => setOpen(true)} className="flex items-center gap-1.5 rounded px-1.5 hover:bg-white/10 hover:text-fg">
        <Radio className={`size-3.5 ${sharing ? "text-red-400" : servers.length ? "text-emerald-400" : ""}`} strokeWidth={1.75} />
        {t("shell.ports.button", { count: servers.length })}
      </button>
      {open && (
        <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && setOpen(false)}>
          <div role="dialog" aria-modal="true" aria-label={t("shell.ports.title")} className="flex max-h-[80vh] w-[30rem] max-w-[calc(100vw-2rem)] flex-col gap-3 overflow-y-auto rounded-xl border border-line-strong bg-card p-5 text-xs text-fg shadow-2xl shadow-black/60">
            <div className="flex items-center gap-2">
              <div className="min-w-0 flex-1">
                <h2 className="text-sm font-medium">{t("shell.ports.title")}</h2>
                <p className="truncate font-mono text-2xs text-muted-fg" title={placeText(root)}>
                  {placeText(root)}
                </p>
              </div>
              <button type="button" aria-label={t("common.close")} title={t("common.close")} onClick={() => setOpen(false)} className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
                <X className="size-3.5" />
              </button>
            </div>
            <SharingStrip shares={shares} onStop={stopShare} />
            {servers.length === 0 ? (
              <p className="leading-relaxed text-muted-fg">{t("shell.ports.none")}</p>
            ) : (
              <ul className="flex flex-col gap-2">
                {servers.map((s) => (
                  <li key={s.url} className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-line bg-bg p-2.5">
                    <div className="min-w-0 flex-1">
                      <span className="block font-mono text-[13px]">localhost:{s.port}</span>
                      <span className="block truncate text-2xs text-muted-fg">{s.process}</span>
                    </div>
                    {stopping === s.port ? (
                      <div className="flex items-center gap-1.5">
                        <span className="text-2xs text-muted-fg">{t("shell.ports.stop_confirm", { process: s.process, port: s.port })}</span>
                        <button type="button" onClick={() => setStopping(0)} className={action}>
                          {t("common.cancel")}
                        </button>
                        <button type="button" autoFocus onClick={() => void stop(s.port)} className="flex h-6 items-center rounded bg-red-600 px-2 text-2xs font-medium text-white hover:bg-red-600/90">
                          {t("shell.ports.stop")}
                        </button>
                      </div>
                    ) : (
                      <div className="flex items-center gap-1.5">
                        <button
                          type="button"
                          onClick={() => {
                            onOpenURL(s.url);
                            setOpen(false);
                          }}
                          className={action}
                        >
                          <ExternalLink className="size-3" /> {t("shell.ports.open")}
                        </button>
                        {sharedPort(shares, s.port) ? (
                          <span className="flex items-center gap-1 text-2xs font-medium text-red-300">
                            <span className="size-1.5 rounded-full bg-red-400" /> {t("browser.start.shared")}
                          </span>
                        ) : (
                          <button type="button" onClick={() => void share(s.port)} className={action}>
                            <Radio className="size-3" /> {t("browser.start.share")}
                          </button>
                        )}
                        <button type="button" onClick={() => setStopping(s.port)} className={`${action} hover:text-red-300`}>
                          <Square className="size-3" /> {t("shell.ports.stop")}
                        </button>
                      </div>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </div>
          {dialog && <ShareDialog state={dialog} shares={shares} onClose={() => setDialog(null)} onChanged={() => void refreshShares()} onStop={stopShare} />}
        </div>
      )}
    </>
  );
}

// The project's orch configuration, from the panel: the keys the dashboard's
// Settings page edits (web/src/lib/settingsSections.ts), saved through PATCH
// /api/config, which is config.Set, the function behind `orch config set`:
// all or nothing, typed, comments kept. Everything else is edited in
// config.yaml, in an editor tab. A configuration that cannot be read says so
// in the panel, which has nothing else to show; a save that fails is a toast.
export function ProjectSettings({ project, onOpenFile, focus, onFocused }: { project: ProjectTasks; onOpenFile: (path: string) => void; focus?: { key: string }; onFocused?: () => void }) {
  const t = useT();
  const url = `${projectBase(project)}/api/config`;
  const [state, setState] = useState<{ data: Effective | null; error: string }>({ data: null, error: "" });
  const [draft, setDraft] = useState<Record<string, string>>({});
  const [saving, setSaving] = useState(false);
  const [reads, setReads] = useState(0); // Refresh, for the list of routes
  const load = useCallback(async () => {
    try {
      const res = await fetch(`${url}/effective`);
      const text = await res.text();
      if (res.ok) setState({ data: JSON.parse(text) as Effective, error: "" });
      else setState((s) => ({ ...s, error: text || String(res.status) }));
    } catch (err) {
      setState((s) => ({ ...s, error: errorText(err) }));
    }
  }, [url]);
  useEffect(() => {
    setState({ data: null, error: "" });
    setDraft({});
    void load();
  }, [load]);

  // The key another screen asked for, once per ask, when the values are there:
  // its row in view, lit for a moment, and the keyboard on its control.
  const panel = useRef<HTMLDivElement>(null);
  const read = !!state.data;
  const [lit, setLit] = useState("");
  useEffect(() => {
    if (!focus || !read) return;
    const row = panel.current?.querySelector<HTMLElement>(`[data-config="${focus.key}"]`);
    row?.scrollIntoView?.({ block: "center" });
    row?.querySelector<HTMLElement>("button, input, select")?.focus({ preventScroll: true });
    setLit(focus.key);
    onFocused?.();
    // onFocused is a new function on each render; the request says when.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [focus, read]);
  useEffect(() => {
    if (!lit) return;
    const timer = setTimeout(() => setLit(""), LIT_MS);
    return () => clearTimeout(timer);
  }, [lit]);

  const { data, error } = state;
  if (!data) return <p className={`px-3 py-6 text-center text-xs ${error ? "text-red-300" : "text-muted-fg"}`}>{error ? t("shell.config.failed", { error }) : t("shell.config.loading")}</p>;
  const values = configValues(data);
  const changed = changedValues(draft, values);
  const dirty = Object.keys(changed).length > 0;
  const save = async () => {
    setSaving(true);
    try {
      setState({ data: await postJSON<Effective>(url, { set: changed }, "PATCH"), error: "" });
      setDraft({});
    } catch (err) {
      toastError(err, (error) => tr("shell.config.not_saved", { error }));
    } finally {
      setSaving(false);
    }
  };
  const rel = relInRoot(parseRoot(project.root).path, data.path);
  const warnings = [...(data.error ? [data.error] : []), ...(data.warnings ?? [])];
  const button = "flex h-6 shrink-0 items-center gap-1 rounded border border-line-strong px-2 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg disabled:opacity-50";
  return (
    <div ref={panel} className="flex min-h-full flex-col gap-3 px-3 pt-3 text-xs">
      <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="font-medium text-muted-fg">{t("shell.config.title")}</h3>
          <p className="truncate font-mono text-2xs text-muted-fg/80" title={data.path}>
            {rel ?? data.path}
          </p>
        </div>
        <button type="button" aria-label={t("common.refresh")} title={t("common.refresh")} onClick={() => { void load(); setReads((n) => n + 1); }} className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
          <RotateCw className="size-3.5" />
        </button>
        {rel && (
          <button type="button" title={t("shell.config.edit_file")} onClick={() => onOpenFile(rel)} className={button}>
            <FilePen className="size-3" /> config.yaml
          </button>
        )}
      </div>
      {warnings.length > 0 && (
        <ul className="flex flex-col gap-1 rounded-md border border-amber-500/40 bg-amber-500/10 px-2 py-1.5 text-amber-200">
          {warnings.map((w) => (
            <li key={w} className="flex gap-1.5">
              <AlertTriangle className="mt-0.5 size-3.5 shrink-0" /> <span className="min-w-0 break-words">{w}</span>
            </li>
          ))}
        </ul>
      )}
      {editedSections(values).map((s) => (
        <section key={s.id}>
          <h4 className="mb-1 text-2xs font-medium text-muted-fg">{t(`shell.config.sec.${s.id}` as MessageKey)}</h4>
          <div className="divide-y divide-line rounded-md border border-line">
            {s.keys.map((key) => (
              <ConfigField key={key} name={key} value={draft[key] ?? values.get(key) ?? ""} lit={lit === key} onChange={(v) => setDraft((d) => ({ ...d, [key]: v }))} />
            ))}
          </div>
        </section>
      ))}
      <p className="text-2xs leading-relaxed text-muted-fg">{t("shell.config.rest")}</p>
      <RouteList project={project} onOpenFile={onOpenFile} reads={reads} />
      <Suspense fallback={null}>
        <ApprovedSettings project={project} />
      </Suspense>
      <div className="sticky bottom-0 -mx-3 mt-auto flex items-center gap-2 border-t border-line bg-card px-3 py-2">
        <span className="min-w-0 flex-1 text-2xs text-muted-fg">{dirty ? t("shell.config.unsaved", { count: Object.keys(changed).length }) : ""}</span>
        <button type="button" disabled={!dirty || saving} onClick={() => setDraft({})} className={button}>

          {t("shell.config.discard")}
        </button>
        <button type="button" disabled={!dirty || saving} onClick={() => void save()} className="flex h-6 shrink-0 items-center rounded bg-accent px-2 text-2xs font-medium text-white hover:bg-accent/90 disabled:opacity-50">
          {t("common.save")}
        </button>
      </div>
    </div>
  );
}

// One key: a switch, a number, a list or a text field (fieldKind), under a
// name a person reads and the key docs/CONFIG.md documents. A credential
// prints MASKED and starts empty; typing replaces it.
// How long the row another screen asked for stays lit, and how it looks: the
// ring comes and goes at once for who asked for less motion.
const LIT_MS = 2000;
const LIT = "data-[lit]:bg-accent/15 data-[lit]:ring-2 data-[lit]:ring-inset data-[lit]:ring-accent motion-safe:transition-colors motion-safe:duration-300";

function ConfigField({ name, value, lit, onChange }: { name: string; value: string; lit: boolean; onChange: (v: string) => void }) {
  const t = useT();
  const field = fieldKind(name, value);
  const label = t(`shell.config.f.${name}` as MessageKey);
  const control = "h-6 min-w-0 rounded border border-line bg-bg px-1.5 font-mono text-2xs text-fg outline-none focus:border-accent";
  const head = (
    <span className="min-w-0 flex-1">
      <span className="block truncate text-xs text-fg/90">{label}</span>
      <code className="block truncate font-mono text-[10px] text-muted-fg/80" title={name}>
        {name}
      </code>
    </span>
  );
  if (field.kind === "bool") {
    const on = value === "true";
    return (
      <div data-config={name} data-lit={lit || undefined} className={`flex items-center gap-3 px-2 py-1.5 ${LIT}`}>
        {head}
        <button type="button" role="switch" aria-checked={on} aria-label={label} onClick={() => onChange(on ? "false" : "true")} className={`relative h-4 w-7 shrink-0 rounded-full ${on ? "bg-accent" : "bg-white/15"}`}>
          <span className={`absolute top-0.5 size-3 rounded-full bg-white transition-[left] ${on ? "left-3.5" : "left-0.5"}`} />
        </button>
      </div>
    );
  }
  const masked = value === MASKED;
  const shown = masked || value === '""' ? "" : value;
  return (
    <label data-config={name} data-lit={lit || undefined} className={`flex items-center gap-3 px-2 py-1.5 ${LIT}`}>
      {head}
      {field.kind === "select" ? (
        <select aria-label={label} value={shown} onChange={(e) => onChange(e.target.value)} className={`${control} w-[45%]`}>
          {field.options.map((o) => (
            <option key={o} value={o}>
              {o || t("shell.config.auto")}
            </option>
          ))}
        </select>
      ) : (
        <input
          aria-label={label}
          type={field.kind === "number" ? "number" : "text"}
          min={field.kind === "number" ? 0 : undefined}
          step={field.kind === "number" ? field.step : undefined}
          value={shown}
          placeholder={masked ? t("shell.config.secret_set") : "—"}
          spellCheck={false}
          onChange={(e) => onChange(e.target.value)}
          className={`${control} ${field.kind === "number" ? "w-20 text-right tabular-nums" : "w-[45%]"}`}
        />
      )}
    </label>
  );
}
