import { useEffect, useRef, useState } from "react";
import { Browser, Events } from "@wailsio/runtime";
import type { Session } from "../../bindings/github.com/Guria-Studio/orch/internal/workspace/models";
import { Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { toastError, toasts } from "../toasts";
import { getLocale, t as tr, useT } from "../i18n";
import { openHome } from "../remoteTerminals";
import { serverToasts, type ServerInfo, type ServersAction } from "../servers";
import { qualify, type RemoteFolder } from "../hosts";
import { RemoteFolderPicker } from "./RemoteFolderPicker";
import { RemoteSessions } from "./RemoteSessions";
import { ServerDialog } from "./ServerDialog";
import { UpgradeConfirm } from "./UpgradeConfirm";
import { useModal } from "./useModal";

// Settings > Servers (C12): saved servers with their state, step, install
// progress and last contact; add (ServerDialog), rename, remove after a
// confirmation, connect / disconnect, the approval page, Retry now and Stop,
// a home terminal, a folder and the sessions of a connected one. The list is
// the window's (App keeps it from the Go side's "server" events through
// useServers); this section renders it and reports what it changed through
// onServer. What an event has new to say (a connect that failed, host.info's
// notices) and what an action reports is a toast; the add dialog keeps a
// target it cannot use beside its field.

/** What closing a server in this app takes with it, for the remove confirmation. */
export type OpenCounts = { terminals: number; folders: number };

const nameOf = (s: Pick<ServerInfo, "name" | "target">) => s.name || s.target;

// Each server as last heard, for the window's life: a server heard again
// does not say an error or a notice again.
const heard = new Map<string, ServerInfo>();
const hear = (info: ServerInfo) => {
  serverToasts(heard.get(info.id), info).forEach(toasts.push);
  heard.set(info.id, info);
};

/**
 * The window's subscription to the servers: each "server" event and the
 * first List go to dispatch, and what they have new to say is a toast. It
 * subscribes before listing, so an event between the two is not lost.
 * Mounted once, by App, whether Settings is open or not.
 */
export function useServers(dispatch: (a: ServersAction) => void) {
  useEffect(() => {
    let gone = false;
    const off = Events.On("server", (ev: { data: ServerInfo }) => (hear(ev.data), dispatch({ type: "server", info: ev.data })));
    ServersApi.List().then(
      (list) => !gone && (list ?? []).forEach((info) => (hear(info), dispatch({ type: "server", info }))),
      (e) => toastError(e),
    );
    return () => {
      gone = true;
      off();
    };
  }, [dispatch]);
}

type SectionProps = {
  servers: ServerInfo[];
  onServer: (a: ServersAction) => void;
  onTerminal: (server: ServerInfo, id: string) => void;
  /** A folder went in through the picker or out of a server's list, or a removed server took its folders: the saved list changed. */
  onFoldersChanged?: () => void;
  /** The folders this Mac added on the servers (Servers.Folders), listed under each with a remove. */
  folders?: readonly RemoteFolder[];
  openCounts?: (server: ServerInfo) => OpenCounts;
  onAttach?: (server: ServerInfo, session: Session) => void;
  hasTab?: (server: ServerInfo, session: Session) => boolean;
  /** > 0 when someone asked for the add dialog (Home's "Add server"); onAddOpened is told once it opened, to set it back. */
  addRequest?: number;
  onAddOpened?: () => void;
  /** The footer's server item asked for this server's sessions: n counts the asks, so the same server can be asked again. */
  sessionsRequest?: SessionsRequest;
};

export type SessionsRequest = { server: string; n: number };

export function ServersSection({ servers, onServer, onTerminal, onFoldersChanged, folders = [], openCounts, onAttach, hasTab, addRequest = 0, onAddOpened, sessionsRequest }: SectionProps) {
  const t = useT();
  const [adding, setAdding] = useState(false);
  const [removing, setRemoving] = useState<ServerInfo | null>(null);
  const [picking, setPicking] = useState<ServerInfo | null>(null);
  const [renaming, setRenaming] = useState<string | null>(null);
  useEffect(() => {
    if (addRequest <= 0) return;
    setAdding(true);
    onAddOpened?.();
  }, [addRequest, onAddOpened]);

  // Runs a bound call; a refusal is a toast in its coded text.
  const run = (p: Promise<unknown>) => p.then(() => {}, (e) => void toastError(e));
  const add = (target: string, name: string) =>
    ServersApi.Add(target, name).then((info) => {
      hear(info);
      onServer({ type: "server", info });
    });
  const remove = (s: ServerInfo) =>
    ServersApi.Remove(s.id).then(() => {
      heard.delete(s.id);
      onServer({ type: "removed", id: s.id });
      onFoldersChanged?.();
    });
  const openTerminal = (s: ServerInfo) => run(openHome(s.id, 80, 24).then((id) => onTerminal(s, id)));

  return (
    <section aria-label={t("remote.servers.title")} className="space-y-3">
      <div className="flex justify-end">
        <button type="button" onClick={() => setAdding(true)} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
          {t("remote.servers.add")}
        </button>
      </div>
      {servers.length === 0 && <p className="text-sm text-muted-fg">{t("remote.servers.empty")}</p>}
      <ul className={servers.length ? "divide-y divide-line rounded-lg border border-line" : ""}>
        {servers.map((s) => (
          <ServerRow
            key={s.id}
            s={s}
            renaming={renaming === s.id}
            onRenameStart={() => setRenaming(s.id)}
            onRenameDone={() => setRenaming(null)}
            run={run}
            onRemove={() => setRemoving(s)}
            onTerminal={() => openTerminal(s)}
            onAddFolder={() => setPicking(s)}
            folders={folders.filter((f) => f.server === s.id).map((f) => f.path)}
            onRemoveFolder={(path) => void run(ServersApi.RemoveFolder(qualify(s.id, path)).then(() => onFoldersChanged?.()))}
            onAttach={(session) => onAttach?.(s, session)}
            hasTab={(session) => hasTab?.(s, session) ?? false}
            request={sessionsRequest?.server === s.id ? sessionsRequest.n : 0}
          />
        ))}
      </ul>
      {picking && <RemoteFolderPicker server={picking} onAdded={() => onFoldersChanged?.()} onClose={() => setPicking(null)} />}
      {adding && <ServerDialog onAdd={add} onClose={() => setAdding(false)} />}
      {removing && <RemoveConfirm server={removing} counts={openCounts?.(removing) ?? { terminals: 0, folders: 0 }} onConfirm={() => remove(removing)} onClose={() => setRemoving(null)} />}
    </section>
  );
}

function ServerRow({ s, renaming, onRenameStart, onRenameDone, run, onRemove, onTerminal, onAddFolder, folders, onRemoveFolder, onAttach, hasTab, request }: { request: number; onAddFolder: () => void; folders: string[]; onRemoveFolder: (path: string) => void; s: ServerInfo; renaming: boolean; onRenameStart: () => void; onRenameDone: () => void; run: (p: Promise<unknown>) => Promise<void>; onRemove: () => void; onTerminal: () => void; onAttach: (session: Session) => void; hasTab: (session: Session) => boolean }) {
  const t = useT();
  const [listing, setListing] = useState(false);
  const btn = "rounded px-1 hover:bg-white/8";
  const row = useRef<HTMLLIElement>(null);
  // The footer asked for this server's sessions (request counts the asks): a
  // connected server shows its listing, an offline one only its row, and
  // either way the row is brought into view.
  useEffect(() => {
    if (request <= 0) return;
    if (s.state === "connected") setListing(true);
    row.current?.scrollIntoView?.({ block: "nearest" });
    // Only a new ask acts: the server's state changing later must not reopen it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [request]);
  return (
    <li ref={row} className="flex flex-wrap items-center gap-1 px-3 py-2 text-[13px]">
      {renaming ? (
        <RenameField
          initial={nameOf(s)}
          onDone={onRenameDone}
          onSave={(name) => run(ServersApi.Rename(s.id, name))}
        />
      ) : (
        <span className="truncate font-medium">{nameOf(s)}</span>
      )}
      {s.name && s.name !== s.target && <span className="truncate font-mono text-2xs text-muted-fg/70">{s.target}</span>}
      <span className="text-xs text-muted-fg">{t(`remote.servers.state.${s.state}` as never)}</span>
      {s.version && (
        <span aria-label={t("remote.servers.version", { version: s.version })} className="font-mono text-2xs text-muted-fg/70">
          orch {s.version}
        </span>
      )}
      <span className="ml-auto flex flex-wrap gap-1 text-xs">
        {s.state === "offline" && (
          <button type="button" className={btn} onClick={() => run(ServersApi.Connect(s.id))}>
            {t("remote.servers.connect")}
          </button>
        )}
        {(s.state === "connecting" || s.state === "connected") && (
          <button type="button" className={btn} onClick={() => run(ServersApi.Disconnect(s.id))}>
            {t("remote.servers.disconnect")}
          </button>
        )}
        {s.state === "reconnecting" && (
          <>
            <button type="button" className={btn} onClick={() => run(ServersApi.RetryNow(s.id))}>
              {t("remote.servers.retry_now")}
            </button>
            <button type="button" className={btn} onClick={() => run(ServersApi.StopRetrying(s.id))}>
              {t("remote.servers.stop")}
            </button>
          </>
        )}
        {s.state === "connected" && (
          <button type="button" className={btn} onClick={onTerminal}>
            {t("remote.servers.open_terminal")}
          </button>
        )}
        {s.state === "connected" && (
          <button type="button" className={btn} onClick={onAddFolder}>
            {t("remote.folder.add", { server: nameOf(s) })}
          </button>
        )}
        {s.state === "connected" && (
          <button type="button" aria-expanded={listing} className={btn} onClick={() => setListing((v) => !v)}>
            {t("remote.servers.sessions", { name: nameOf(s) })}
          </button>
        )}
        <button type="button" className={btn} onClick={onRenameStart}>
          {t("remote.servers.rename")}
        </button>
        <button type="button" className={btn} onClick={onRemove}>
          {t("remote.servers.remove")}
        </button>
      </span>
      <Progress s={s} />
      {/* The folder stays on the server: this Mac only stops listing it. */}
      {folders.length > 0 && (
        <ul className="w-full space-y-0.5 text-xs text-muted-fg">
          {folders.map((path) => (
            <li key={path} className="flex items-center gap-1.5">
              <span className="min-w-0 flex-1 truncate font-mono select-text" title={path}>
                {path}
              </span>
              <button type="button" className={btn} aria-label={t("remote.folder.remove", { path, server: nameOf(s) })} title={t("remote.folder.remove", { path, server: nameOf(s) })} onClick={() => onRemoveFolder(path)}>
                ×
              </button>
            </li>
          ))}
        </ul>
      )}
      {s.upgrade && <UpgradeConfirm server={s} />}
      {listing && s.state === "connected" && <RemoteSessions serverId={s.id} name={nameOf(s)} hasTab={hasTab} onAttach={onAttach} />}
    </li>
  );
}

// The step a connecting server is at, install progress, the approval prompt,
// and the last contact of one that is reconnecting.
function Progress({ s }: { s: ServerInfo }) {
  const t = useT();
  const connecting = s.state === "connecting";
  return (
    <div className="flex w-full flex-col gap-0.5 text-xs text-muted-fg">
      {connecting && s.step && <span>{t(`remote.servers.step.${s.step}` as never, { server: nameOf(s) })}</span>}
      {connecting && s.step === "installing" && <span>{t("remote.servers.install_progress", { percent: Math.round(Math.max(0, Math.min(1, s.progress)) * 100) })}</span>}
      {connecting && s.step === "approving" && s.url && <ApprovalPrompt server={nameOf(s)} url={s.url} />}
      {s.state === "reconnecting" && <span>{t("remote.servers.last_contact", { since: contact(s.lastContact) })}</span>}
    </div>
  );
}

function contact(iso: string): string {
  if (!iso) return tr("remote.servers.never_contacted");
  const d = new Date(iso);
  return Number.isNaN(d.getTime()) ? iso : d.toLocaleString(getLocale());
}

// Only an https page is handed to the system browser.
function ApprovalPrompt({ server, url }: { server: string; url: string }) {
  const t = useT();
  const safe = url.startsWith("https://");
  return (
    <div className="flex flex-col gap-1 rounded-md bg-amber-300/10 p-1.5">
      <span className="font-medium text-amber-300">{t("remote.servers.approval.title")}</span>
      <span>{t("remote.servers.approval.body", { server })}</span>
      {safe && (
        <button type="button" className="self-start rounded border border-line-strong px-2 py-0.5 text-fg hover:bg-white/8" onClick={() => void Browser.OpenURL(url)}>
          {t("remote.servers.approval.open")}
        </button>
      )}
    </div>
  );
}

function RenameField({ initial, onSave, onDone }: { initial: string; onSave: (name: string) => Promise<void>; onDone: () => void }) {
  const t = useT();
  const [value, setValue] = useState(initial);
  const ref = useRef<HTMLInputElement>(null);
  useEffect(() => ref.current?.select(), []);
  const save = () => {
    const v = value.trim();
    if (v && v !== initial) void onSave(v);
    onDone();
  };
  return (
    <input
      ref={ref}
      aria-label={t("remote.servers.rename")}
      value={value}
      onChange={(e) => setValue(e.target.value)}
      onKeyDown={(e) => (e.key === "Enter" ? save() : e.key === "Escape" && onDone())}
      onBlur={onDone}
      className="min-w-0 flex-1 rounded-md bg-white/5 px-1 text-[13px]"
    />
  );
}

// What closing this server takes with it, named before anything is removed.
// A remove that fails is a toast and keeps the dialog open.
function RemoveConfirm({ server, counts, onConfirm, onClose }: { server: ServerInfo; counts: OpenCounts; onConfirm: () => Promise<unknown>; onClose: () => void }) {
  const t = useT();
  const [working, setWorking] = useState(false);
  // Not while it is being removed: that cannot be interrupted.
  const { box, first: cancel } = useModal(() => !working && onClose());
  const name = nameOf(server);
  const go = async () => {
    setWorking(true);
    try {
      await onConfirm();
      onClose();
    } catch (e) {
      toastError(e);
      setWorking(false);
    }
  };
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && !working && onClose()}>
      <div ref={box} role="alertdialog" aria-modal="true" aria-labelledby="server-remove-title" aria-describedby="server-remove-body" className="w-[420px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl">
        <h2 id="server-remove-title" className="text-sm font-semibold">
          {t("remote.servers.remove_confirm.title", { name })}
        </h2>
        <p id="server-remove-body" className="mt-2 text-xs text-muted-fg">
          {t("remote.servers.remove_confirm.body", { name, terminals: counts.terminals, folders: counts.folders })}
        </p>
        <div className="mt-4 flex justify-end gap-2">

          <button ref={cancel} type="button" onClick={onClose} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("remote.servers.cancel")}
          </button>
          <button type="button" disabled={working} onClick={() => void go()} className="rounded-md bg-red-600 px-3 py-1.5 text-xs font-medium text-white hover:bg-red-500 disabled:opacity-50">
            {t("remote.servers.remove_confirm.action")}
          </button>
        </div>
      </div>
    </div>
  );
}

/** The title of a server's home terminal tab. */
export const homeTitle = (s: Pick<ServerInfo, "name" | "target">) => tr("remote.servers.terminal", { name: s.name || s.target });
