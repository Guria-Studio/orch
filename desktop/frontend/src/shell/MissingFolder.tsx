import { useEffect, useRef, useState } from "react";
import { FolderX } from "lucide-react";
import { Projects, Servers } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { copyText } from "../clipboard";
import { errorText } from "../coded";
import { hostLabel, parseRoot } from "../hosts";
import { useT } from "../i18n";
import "../i18n/missing";
import { hostTone, type ServerInfo } from "../servers";
import { toastError } from "../toasts";
import { isTaskWorktreeRoot } from "../worktrees";

/** What to add for `root` to work again: its project for a task worktree (admitted only through it), else itself. */
export const folderToAdd = (root: string): string => (isTaskWorktreeRoot(root) ? root.replace(/\/?\.worktrees\/[^/]+\/*$/, "") : root);

// A tab whose folder orch does not serve (#980), in place of a view whose
// every call would be refused: it is no longer added, or it is still in the
// saved list but was not there when the list was opened (its drive was not
// connected). The tab stays open: adding the folder again, or trying it again,
// brings its view back, with a file's unsaved draft, which shows here
// meanwhile. As a banner it sits above a conversation that can still be read.
export function MissingFolder({
  root,
  lists,
  servers,
  banner,
  draft,
  onAdded,
  onServers,
}: {
  root: string;
  /** Another value each time the folders are read: what is saved is asked again. */
  lists?: unknown;
  servers: readonly ServerInfo[];
  banner?: boolean;
  /** The unsaved text of the tab's file. */
  draft?: { name: string; text: string };
  /** The folder is in the saved list again: read the lists that show it. */
  onAdded: (root: string) => Promise<void>;
  /** Opens Settings > Servers, to add one. */
  onServers: () => void;
}) {
  const t = useT();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [copied, setCopied] = useState(false);
  const live = useRef(true);
  useEffect(() => {
    live.current = true;
    return () => void (live.current = false);
  }, []);
  const folder = folderToAdd(root);
  const { host, path } = parseRoot(folder);
  const local = host === "local";
  const server = servers.find((s) => s.id === host);
  const tone = hostTone(server?.state);

  // What of this Mac's saved list covers the folder: "" is no longer added,
  // null not known yet, when nothing is said.
  const [entry, setEntry] = useState<string | null>(local ? null : "");
  useEffect(() => {
    if (!local) return;
    let current = true;
    const set = (e: string) => void (current && setEntry(e));
    Projects.SavedEntry(folder).then(set, () => set(""));
    return () => void (current = false);
  }, [local, folder, lists]);

  const add = async () => {
    setBusy(true);
    setError("");
    try {
      if (local) await Projects.Add(entry || folder);
      else await Servers.AddFolder(host, path);
      await onAdded(folder);
      // Still here: the folder was already in the saved list, and does not open.
      if (live.current) setError(t("missing.unopened"));
    } catch (err) {
      if (live.current) setError(errorText(err));
    } finally {
      if (live.current) setBusy(false);
    }
  };

  const [hint, label, act, waiting] =
    !local && !server
      ? [t("missing.server_gone"), t("missing.open_servers"), onServers, false]
      : !local && tone !== "online"
        ? [
            t("missing.connect_hint", { server: hostLabel(host, servers) }),
            t(tone === "connecting" ? "remote.servers.state.connecting" : "remote.servers.connect"),
            () => void Servers.Connect(host).catch(toastError),
            tone === "connecting",
          ]
        : entry
          ? [t("missing.not_found_hint"), t("shell.init.try_again"), () => void add(), busy]
          : [t("missing.hint"), t(busy ? "missing.adding" : "missing.add"), () => void add(), busy];

  if (entry === null) return null;
  const title = t(entry ? "missing.not_found" : "missing.title");

  const button = (
    <button type="button" disabled={waiting} onClick={act} className="shrink-0 rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white hover:bg-accent/90 disabled:opacity-50">
      {label}
    </button>
  );
  const where = (
    <div className="truncate font-mono text-xs text-muted-fg select-text" title={path}>
      {server ? `${hostLabel(host, servers)}: ${path}` : path}
    </div>
  );
  const failed = error && (
    <p role="alert" className="text-xs text-red-400 select-text">
      {error}
    </p>
  );

  if (banner)
    return (
      <section aria-label={title} className="flex shrink-0 items-center gap-3 border-b border-line bg-card px-4 py-2.5">
        <FolderX className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
        <div className="min-w-0 flex-1 space-y-0.5">
          <h2 className="text-sm font-medium">{title}</h2>
          {where}
          <p className="text-xs text-muted-fg">{hint}</p>
          {failed}
        </div>
        {button}
      </section>
    );
  return (
    <section aria-label={title} className="flex h-full flex-col">
      <div className={`flex flex-col items-center justify-center gap-3 p-8 text-center ${draft ? "shrink-0" : "min-h-0 flex-1"}`}>
        <FolderX className="size-8 text-muted-fg/50" strokeWidth={1.5} />
        <h2 className="text-base font-semibold">{title}</h2>
        <div className="max-w-full">{where}</div>
        <p className="max-w-sm text-sm text-muted-fg">{hint}</p>
        {button}
        {failed}
      </div>
      {draft && (
        <div className="flex min-h-0 flex-1 flex-col border-t border-line">
          <div className="flex shrink-0 items-center gap-3 px-4 py-2 text-xs text-muted-fg">
            <span className="min-w-0 flex-1 [overflow-wrap:anywhere]">{t("missing.draft", { name: draft.name })}</span>
            <button type="button" onClick={() => void copyText(draft.text).then(() => setCopied(true), toastError)} className="shrink-0 rounded-md border border-line-strong px-2.5 py-1 hover:bg-hover hover:text-fg">
              {t(copied ? "common.copied" : "common.copy")}
            </button>
          </div>
          <pre className="min-h-0 flex-1 overflow-auto px-4 pb-4 font-mono text-xs whitespace-pre select-text">{draft.text}</pre>
        </div>
      )}
    </section>
  );
}
