import { useCallback, useEffect, useState } from "react";
import { AlertTriangle, ExternalLink, FilePen, Radio, RotateCw, Square, X } from "lucide-react";
import { Browser, Tunnels } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Listener } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { ProjectTasks } from "../api";
import { errorText } from "../coded";
import { relInRoot } from "../composer";
import { useT } from "../i18n";
import { sharedPort } from "../shares";
import { ShareDialog, SharingStrip, useShares, type ShareDialogState } from "./Shares";

// Two views of the folder itself: its local servers (the status bar's Ports
// button and its dialog: open one in a browser tab, share it through a
// Cloudflare quick tunnel, or stop it) and the right panel's Settings tab (the
// project's orch configuration).

// The status bar's Ports button: how many servers started from the folder are
// listening, re-read every 15 s (every 3 s while its dialog is open, so one
// started or stopped shows at once), with a red dot while one is shared.
export function PortsButton({ root, onOpenURL }: { root: string; onOpenURL: (url: string) => void }) {
  const t = useT();
  const [servers, setServers] = useState<Listener[]>([]);
  const [error, setError] = useState("");
  const [open, setOpen] = useState(false);
  const { shares, refresh: refreshShares } = useShares();
  const [dialog, setDialog] = useState<ShareDialogState | null>(null);
  const [stopping, setStopping] = useState(0); // the port whose Stop waits for its confirmation

  const load = useCallback(async () => {
    try {
      setServers(((await Browser.Listening(root)) ?? []).filter((s) => s.matched));
      setError("");
    } catch (err) {
      setError(errorText(err));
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
      .catch((err) => setError(errorText(err)))
      .finally(() => void refreshShares());
  };
  // Nothing is exposed here: the backend says what would happen and hands a
  // one-time token, and only the dialog's confirm button uses it.
  const share = async (port: number) => {
    setError("");
    try {
      const cap = await Tunnels.Capability();
      if (!cap.available) return setDialog({ kind: "install", cap });
      setDialog({ kind: "confirm", facts: await Tunnels.PrepareShare(root, port) });
    } catch (err) {
      setError(errorText(err));
    }
  };
  // Stop is the process's own SIGTERM; the Go side refuses a port that is not
  // one of this folder's servers.
  const stop = async (port: number) => {
    setStopping(0);
    setError("");
    try {
      await Browser.StopServer(root, port);
      window.setTimeout(() => void load(), 400);
    } catch (err) {
      setError(errorText(err));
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
                <p className="truncate font-mono text-2xs text-muted-fg" title={root}>
                  {root}
                </p>
              </div>
              <button type="button" aria-label={t("common.close")} title={t("common.close")} onClick={() => setOpen(false)} className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
                <X className="size-3.5" />
              </button>
            </div>
            {error && (
              <p role="alert" className="text-red-400">
                {error}
              </p>
            )}
            <SharingStrip shares={shares} onStop={stopShare} onError={setError} />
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

// /api/config/effective (internal/dashboard/settingsroutes.go): the values orch
// runs this project with, defaults included.
type Effective = { path: string; sections: { name: string; entries: { key: string; value: string }[] }[] | null; sources: string[] | null; warnings: string[] | null; error?: string };

// The project's orch configuration as it is in effect, read-only: it is
// edited where it lives, config.yaml, in an editor tab.
// ponytail: no form here; the dashboard's PATCH /api/config is there if
// editing single values in place turns out to be wanted.
export function ProjectSettings({ project, onOpenFile }: { project: ProjectTasks; onOpenFile: (path: string) => void }) {
  const t = useT();
  const [state, setState] = useState<{ data: Effective | null; error: string }>({ data: null, error: "" });
  const load = useCallback(async () => {
    try {
      const res = await fetch(`/p/${encodeURIComponent(project.project_id)}/api/config/effective`);
      const text = await res.text();
      if (res.ok) setState({ data: JSON.parse(text) as Effective, error: "" });
      else setState((s) => ({ ...s, error: text || String(res.status) }));
    } catch (err) {
      setState((s) => ({ ...s, error: errorText(err) }));
    }
  }, [project.project_id]);
  useEffect(() => {
    setState({ data: null, error: "" });
    void load();
  }, [load]);

  const { data, error } = state;
  if (!data) return <p className={`px-3 py-6 text-center text-xs ${error ? "text-red-300" : "text-muted-fg"}`}>{error ? t("shell.config.failed", { error }) : t("shell.config.loading")}</p>;
  const rel = relInRoot(project.root, data.path);
  const warnings = [...(data.error ? [data.error] : []), ...(data.warnings ?? [])];
  return (
    <div className="flex flex-col gap-3 px-3 py-3 text-xs">
      <div className="flex items-center gap-2">
        <div className="min-w-0 flex-1">
          <h3 className="font-medium text-muted-fg">{t("shell.config.title")}</h3>
          <p className="truncate font-mono text-2xs text-muted-fg/80" title={data.path}>
            {rel ?? data.path}
          </p>
        </div>
        <button type="button" aria-label={t("common.refresh")} title={t("common.refresh")} onClick={() => void load()} className="flex size-6 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
          <RotateCw className="size-3.5" />
        </button>
        {rel && (
          <button type="button" onClick={() => onOpenFile(rel)} className="flex h-6 shrink-0 items-center gap-1 rounded border border-line-strong px-2 text-2xs text-muted-fg hover:bg-white/10 hover:text-fg">
            <FilePen className="size-3" /> {t("common.edit")}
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
      {(data.sections ?? []).map((s) => (
        <section key={s.name}>
          <h4 className="mb-1 text-2xs font-medium text-muted-fg">{s.name}</h4>
          <dl className="divide-y divide-line rounded-md border border-line">
            {s.entries.map((e) => (
              <div key={e.key} className="flex items-baseline justify-between gap-3 px-2 py-1">
                <dt className="min-w-0 truncate font-mono text-2xs text-muted-fg" title={e.key}>
                  {e.key}
                </dt>
                <dd className="max-w-[55%] truncate text-right font-mono text-2xs tabular-nums select-text" title={e.value}>
                  {e.value}
                </dd>
              </div>
            ))}
          </dl>
        </section>
      ))}
    </div>
  );
}
