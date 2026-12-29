import { useEffect, useRef, useSyncExternalStore, type KeyboardEvent } from "react";
import { visible } from "../agentTrust";
import { dirtyKeys, subscribeDrafts } from "../editor";
import { useT } from "../i18n";
import "../i18n/quit";
import type { UnsavedFile } from "../models";
import { quitStore, unsavedFiles, type QuitStore } from "../quit";
import { tabKey } from "../tabs";
import { placeText } from "../hosts";

// The question before quitting (quit.ts): the files with unsaved changes,
// apart those whose text has no copy on disk and would be lost, and the
// conversations at work, which quitting stops. Cancel has the focus, so Enter
// does not quit; Escape and a click outside are Cancel too. With an update to
// install, it is named, with the server sessions the new version ends, and one
// may quit without installing. Tab stays inside,
// and the focus goes back where it was. It sits above the other dialogs (z-50,
// the file conflict one mounts after this root) and under the toasts (z-60):
// Go waits for an answer, so nothing may cover it.

// How many files of a list are named.
const SHOWN = 5;

function Files({ id, label, files, warn }: { id: string; label: string; files: UnsavedFile[]; warn?: boolean }) {
  const t = useT();
  if (!files.length) return null;
  return (
    <div role="group" aria-labelledby={id} className={warn ? "rounded-md border border-amber-600/50 bg-amber-600/10 p-2" : undefined}>
      <p id={id} className={warn ? "text-fg" : "text-muted-fg"}>
        {label}
      </p>
      <ul className="mt-1 space-y-0.5 font-mono text-[11px]">
        {files.slice(0, SHOWN).map((f) => {
          const parts = f.path.split("/");
          const name = parts.pop() ?? f.path;
          return (
            <li key={tabKey({ kind: "file", root: f.root, path: f.path })} title={visible(placeText([f.root, ...parts].join("/")))} className="break-all">
              {visible(name)}
            </li>
          );
        })}
      </ul>
      {files.length > SHOWN ? <p className="mt-0.5 text-muted-fg">{t("quit.more", { count: files.length - SHOWN })}</p> : null}
    </div>
  );
}

export function QuitDialog({ store = quitStore }: { store?: QuitStore }) {
  const t = useT();
  const q = useSyncExternalStore(store.subscribe, store.snapshot);
  useSyncExternalStore(subscribeDrafts, dirtyKeys); // a file saved meanwhile leaves the list
  const cancel = useRef<HTMLButtonElement>(null);
  const box = useRef<HTMLDivElement>(null);
  const open = !!q;
  const round = q?.round;
  // A copy can fail, or succeed, while the question shows.
  useSyncExternalStore(store.subscribeKept, () => (q ? unsavedFiles(q).map((f) => (store.isKept(f) ? "1" : "0")).join("") : ""));
  // Before the effect below takes the focus.
  useEffect(() => {
    if (!open) return;
    const before = document.activeElement as HTMLElement | null;
    return () => before?.focus?.();
  }, [open]);
  // From an effect, so only once the question is on screen: if it cannot be
  // drawn, the Go side quits by itself.
  useEffect(() => {
    if (round === undefined) return;
    cancel.current?.focus();
    store.ack(round);
  }, [round, store]);
  if (!q) return null;
  const files = unsavedFiles(q);
  const chats = q.chats ?? [];
  const onKeyDown = (e: KeyboardEvent) => {
    if (e.key === "Escape") {
      e.preventDefault();
      store.answer(false);
    } else if (e.key === "Tab") {
      const els = Array.from(box.current?.querySelectorAll<HTMLElement>("button") ?? []);
      const i = els.indexOf(document.activeElement as HTMLElement);
      const next = e.shiftKey ? (i <= 0 ? els.length - 1 : i - 1) : (i + 1) % els.length;
      e.preventDefault();
      els[next]?.focus();
    }
  };
  return (
    <div className="fixed inset-0 z-[55] flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && store.answer(false)}>
      {/* tabIndex: a click on its text keeps the focus, and Escape, in here. */}
      <div ref={box} data-above="" role="alertdialog" tabIndex={-1} aria-modal="true" aria-labelledby="quit-title" aria-describedby="quit-body" onKeyDown={onKeyDown} className="w-[480px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl outline-none">
        <h2 id="quit-title" className="text-sm font-semibold">
          {t("quit.title")}
        </h2>
        <div id="quit-body" className="mt-2 max-h-[60vh] space-y-3 overflow-auto text-xs">
          <Files id="quit-files" label={t("quit.files")} files={files.filter(store.isKept)} />
          <Files id="quit-lost" label={t("quit.files_lost")} files={files.filter((f) => !store.isKept(f))} warn />
          {chats.length ? (
            <div role="group" aria-labelledby="quit-chats">
              <p id="quit-chats" className="text-muted-fg">
                {t("quit.chats")}
              </p>
              <ul className="mt-1 space-y-0.5">
                {chats.map((c, i) => (
                  <li key={i} className="break-all">
                    <span className="font-medium">{visible(c.agent)}</span> <span className="font-mono text-[11px] text-muted-fg">{visible(placeText(c.folder))}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          {q.update ? (
            <div role="group" aria-labelledby="quit-update" className="rounded-md border border-line-strong p-2">
              <p id="quit-update" className="font-medium">
                {t("quit.update", { version: q.update.version })}
              </p>
              <p className="mt-1">{t("quit.update_installs")}</p>
              {q.update.servers?.length ? (
                <>
                  <p className="mt-2 text-muted-fg">{t("quit.update_servers", { version: q.update.version })}</p>
                  <ul className="mt-1 space-y-0.5">
                    {q.update.servers.map((s, i) => (
                      <li key={i} className="break-all">
                        {t("quit.update_sessions", { name: visible(s.name), count: s.sessions })}
                      </li>
                    ))}
                  </ul>
                </>
              ) : null}
            </div>
          ) : null}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button ref={cancel} type="button" onClick={() => store.answer(false)} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("common.cancel")}
          </button>
          {q.update ? (
            <button type="button" onClick={() => store.answer(true, true)} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
              {t("quit.without_installing")}
            </button>
          ) : null}
          <button type="button" onClick={() => store.answer(true)} className="rounded-md bg-amber-700 px-3 py-1.5 text-xs font-medium text-white hover:bg-amber-800">
            {t(q.update ? "quit.and_install" : "quit.confirm")}
          </button>
        </div>
      </div>
    </div>
  );
}
