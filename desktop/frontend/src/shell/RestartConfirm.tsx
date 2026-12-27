import { useEffect, useRef, useState, type KeyboardEvent, type ReactNode } from "react";
import { Updates } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { visible } from "../agentTrust";
import { draftStore } from "../draftStore";
import { dirtyKeys, draftOf } from "../editor";
import { useT } from "../i18n";
import type { RestartImpact } from "../models";
import { updateStore, useUpdates } from "../updates";

// The question before Restart now (updates.ts): what closes at once, what the
// servers lose at the next connection and what goes on. Later has the focus and
// Escape is Later; the update is then installed when orch is quit. RestartNow
// quits without the quit question, so the drafts are written first and a text
// that could not be kept is named before it is lost.

// How long a yes waits for the drafts file, as the quit question does.
const FLUSH_LIMIT_MS = 2000;

type File = { root: string; path: string };

const sameFile = (a: File, b: File) => a.root === b.root && a.path === b.path;

/** The files with unsaved changes whose last copy on disk failed. */
const unkept = (): File[] =>
  [...dirtyKeys()].flatMap((key) => {
    const d = draftOf(key);
    return d && draftStore.kept(d.root, d.path) === false ? [{ root: d.root, path: d.path }] : [];
  });

/** Both records of the files with no copy: the page's and the Go side's. */
const lostNow = (i: RestartImpact | null): File[] => {
  const all = unkept();
  for (const f of i?.lost ?? []) if (!all.some((a) => sameFile(a, f))) all.push({ root: f.root, path: f.path });
  return all;
};

/** The drafts written, or as long as a yes waits for them. */
const flushed = () => Promise.race([draftStore.flush(), new Promise((done) => setTimeout(done, FLUSH_LIMIT_MS))]);

export function RestartConfirm() {
  const { status, confirm } = useUpdates();
  if (!confirm) return null;
  return <Question version={status?.version ?? ""} atQuit={!!status?.atQuit} working={status?.phase === "restarting"} />;
}

function Question({ version, atQuit, working }: { version: string; atQuit: boolean; working: boolean }) {
  const t = useT();
  const [impact, setImpact] = useState<RestartImpact | null>(null);
  const [lost, setLost] = useState<File[]>([]);
  const [unchecked, setUnchecked] = useState(false);
  const [waiting, setWaiting] = useState(false);
  const later = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const before = document.activeElement as HTMLElement | null;
    later.current?.focus();
    let live = true;
    // The drafts first, so that what is said to be lost is not only unwritten.
    void flushed()
      .then(() => Updates.Impact())
      .then(
        (i) => {
          if (!live) return;
          setImpact(i);
          setLost(lostNow(i));
        },
        (e) => {
          console.warn("orch: what a restart closes could not be read", e);
          if (!live) return;
          setUnchecked(true);
          setLost(unkept());
        },
      );
    return () => {
      live = false;
      before?.focus?.();
    };
  }, []);

  const restart = async () => {
    setWaiting(true);
    await flushed();
    const fresh = await Updates.Impact().catch(() => null);
    if (fresh) setImpact(fresh);
    const now = lostNow(fresh);
    // Once said, the person's second press goes.
    if (now.some((f) => !lost.some((l) => sameFile(l, f)))) setLost(now);
    else await updateStore.restart();
    setWaiting(false);
  };
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      updateStore.later();
    } else if (e.key === "Tab") {
      const els = Array.from(box.current?.querySelectorAll<HTMLElement>("button") ?? []);
      const i = els.indexOf(document.activeElement as HTMLElement);
      const next = e.shiftKey ? (i <= 0 ? els.length - 1 : i - 1) : (i + 1) % els.length;
      e.preventDefault();
      els[next]?.focus();
    }
  };

  // Kept are the unsaved files that are not among the lost ones.
  const kept = impact ? Math.max(0, impact.unsaved - lost.length) : 0;
  const closes = impact
    ? [
        impact.terminals > 0 && t("shell.restart.terminals", { count: impact.terminals }),
        impact.conversations > 0 && t("shell.restart.conversations", { count: impact.conversations }),
        impact.busy > 0 && t("shell.restart.busy", { count: impact.busy }),
        impact.links > 0 && t("shell.restart.links", { count: impact.links }),
        kept > 0 && t("shell.restart.unsaved", { count: kept }),
      ].filter((line): line is string => !!line)
    : [];
  const servers = impact?.servers ?? [];

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && updateStore.later()}>
      <div ref={box} role="alertdialog" tabIndex={-1} aria-modal="true" aria-labelledby="restart-title" aria-describedby="restart-body" onKeyDown={onKeyDown} className="w-[480px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl outline-none">
        <h2 id="restart-title" className="text-sm font-semibold">
          {t("shell.restart.title", { version })}
        </h2>
        <div id="restart-body" className="mt-2 max-h-[60vh] space-y-3 overflow-auto text-xs">
          {impact && (
            <Group id="restart-closes" label={t("shell.restart.closes")}>
              {closes.length ? (
                <ul className="mt-1 space-y-0.5">
                  {closes.map((line) => (
                    <li key={line}>{line}</li>
                  ))}
                </ul>
              ) : (
                <p className="mt-1">{t("shell.restart.nothing")}</p>
              )}
            </Group>
          )}
          {unchecked && !impact && <p>{t("shell.restart.unchecked")}</p>}
          {servers.length > 0 && (
            <Group id="restart-servers" label={t("shell.restart.servers")}>
              <ul className="mt-1 space-y-0.5">
                {servers.map((s, i) => (
                  <li key={i} className="break-all">
                    {t("shell.restart.sessions", { name: visible(s.name), count: s.sessions })}
                  </li>
                ))}
              </ul>
              <p className="mt-1">{t("shell.restart.servers_hint", { version })}</p>
            </Group>
          )}
          <Group id="restart-keeps" label={t("shell.restart.keeps")}>
            <p className="mt-1">{t("shell.restart.keeps_hint")}</p>
          </Group>
          {lost.length > 0 && (
            <div role="alert" className="rounded-md border border-amber-600/50 bg-amber-600/10 p-2">
              <p>{t("shell.restart.lost")}</p>
              <ul className="mt-1 space-y-0.5 font-mono text-[11px]">
                {lost.map((f) => (
                  <li key={`${f.root}/${f.path}`} className="break-all">
                    {visible(f.path)}
                  </li>
                ))}
              </ul>
            </div>
          )}
        </div>
        <div className="mt-4 flex items-center justify-end gap-2">
          <span className="mr-auto text-[11px] text-muted-fg">{t(atQuit ? "shell.restart.later_hint" : "shell.restart.later_manual_hint")}</span>
          <button ref={later} type="button" onClick={updateStore.later} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("shell.restart.later")}
          </button>
          <button type="button" disabled={waiting || working || (!impact && !unchecked)} onClick={() => void restart()} className="rounded-md bg-amber-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-500 disabled:opacity-60">
            {t(lost.length ? "shell.restart.confirm_lose" : "shell.restart.confirm")}
          </button>
        </div>
      </div>
    </div>
  );
}

function Group({ id, label, children }: { id: string; label: string; children: ReactNode }) {
  return (
    <div role="group" aria-labelledby={id}>
      <p id={id} className="text-muted-fg">
        {label}
      </p>
      {children}
    </div>
  );
}
