import { useEffect, useState } from "react";
import { Servers as ServersApi } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { causeOf, errorText } from "../coded";
import { toastError } from "../toasts";
import { useT } from "../i18n";
import { useModal } from "./useModal";
import { breadcrumbs, joinPath, parentPath, validateTypedPath } from "../remoteFolderPicker";

// The remote folder picker (C12, FR-22): browse a connected server's
// directories from the SSH user's home, or type an absolute path, then add it
// with Servers.AddFolder. A path the server refuses (missing, not a folder,
// not absolute, or too broad to add: "/", home, a system root) is said under
// the path field, to correct it, and adds nothing; a listing or an add that fails otherwise is a toast. onAdded gets
// the qualified root once it went through.
//
// With onPick it chooses a folder instead of adding one (the clone and create
// dialogs' "Create it in" on a server): the folder listed, a row or the typed
// path goes to onPick, and nothing is added.
const PATH_CODES = new Set(["remote.not_a_folder", "remote.folder_too_broad", "remote.bad_target", "files.not_added"]);

export function RemoteFolderPicker({
  server,
  onAdded,
  onPick,
  onClose,
}: {
  server: { id: string; name: string; target: string };
  onAdded?: (root: string) => void;
  onPick?: (path: string) => void;
  onClose: () => void;
}) {
  const t = useT();
  const name = server.name || server.target;
  const [at, setAt] = useState<string | null>(null); // the directory being listed; null = home, not yet known
  const [dirs, setDirs] = useState<string[] | null>(null);
  const [typed, setTyped] = useState("");
  const [error, setError] = useState("");
  const [working, setWorking] = useState(false);
  // Not while the folder is being added: that cannot be interrupted.
  const { box, first } = useModal(() => !working && onClose());

  // at === null lists the SSH user's home; the list's own path then becomes `at`.
  const [target, setTarget] = useState("");
  useEffect(() => {
    let live = true;
    setDirs(null);
    ServersApi.Browse(server.id, target).then(
      (list) => {
        if (!live) return;
        setAt(list.path);
        setDirs(list.dirs ?? []);
      },
      (e) => {
        if (!live) return;
        setDirs([]);
        toastError(e);
      },
    );
    return () => {
      live = false;
    };
  }, [server.id, target]);

  const add = async (path: string) => {
    if (onPick) {
      onPick(path);
      onClose();
      return;
    }
    if (working) return;
    setWorking(true);
    setError("");
    try {
      const root = await ServersApi.AddFolder(server.id, path);
      onAdded?.(root);
      onClose();
    } catch (e) {
      if (PATH_CODES.has(causeOf(e)?.code ?? "")) setError(errorText(e));
      else toastError(e);
      setWorking(false);
    }
  };
  const addTyped = () => {
    if (onPick && !typed.trim() && at) return void add(at); // the folder listed
    const v = validateTypedPath(typed);
    if (!v.ok) return setError(v.reason === "relative" ? t("remote.folder.picker.path_invalid") : "");
    void add(v.path);
  };

  const link = "rounded px-1 hover:bg-white/8";
  const rowAction = onPick ? "remote.folder.picker.choose" : "remote.folder.picker.add";
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]" onMouseDown={(e) => e.target === e.currentTarget && !working && onClose()}>
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="remote-folder-title" className="w-[460px] max-w-[92vw] rounded-xl border border-line-strong bg-card p-4 shadow-2xl">
        <h2 id="remote-folder-title" className="text-sm font-semibold">
          {onPick ? t("addproject.parent_choose_on", { server: name }) : t("remote.folder.picker.title", { server: name })}
        </h2>
        <nav aria-label={t("remote.folder.picker.browse", { server: name })} className="mt-2 flex flex-wrap items-center gap-1 text-xs">
          <button ref={first} type="button" className={link} onClick={() => setTarget("")}>
            {t("remote.folder.picker.home")}
          </button>
          {at && at !== "/" && (
            <button type="button" className={link} onClick={() => setTarget(parentPath(at))}>
              {t("remote.folder.picker.up")}
            </button>
          )}
          {at && breadcrumbs(at).map((c) => (
            <button key={c.path} type="button" className={link} onClick={() => setTarget(c.path)}>
              / {c.name}
            </button>
          ))}
        </nav>
        <div className="mt-2 max-h-60 overflow-auto rounded-md border border-line-strong p-1 text-[13px]">
          {dirs === null && <p className="text-xs text-muted-fg">{t("remote.folder.picker.loading")}</p>}
          {dirs?.length === 0 && <p className="text-xs text-muted-fg">{t("remote.folder.picker.empty")}</p>}
          <ul>
            {dirs?.map((d) => (
              <li key={d} className="flex items-center gap-1">
                <button type="button" title={d} className={`${link} min-w-0 flex-1 truncate text-left`} onClick={() => setTarget(joinPath(at ?? "", d))}>
                  {d}
                </button>
                <button type="button" aria-label={`${t(rowAction)}: ${d}`} className={`${link} text-xs`} onClick={() => void add(joinPath(at ?? "", d))}>
                  {t(rowAction)}
                </button>
              </li>
            ))}
          </ul>
        </div>
        <div className="mt-3 flex flex-col gap-1">
          <input
            aria-label={t("remote.folder.picker.path")}
            placeholder="/srv/app"
            value={typed}
            onChange={(e) => (setTyped(e.target.value), setError(""))}
            onKeyDown={(e) => e.key === "Enter" && addTyped()}
            aria-invalid={error ? true : undefined}
            aria-describedby={error ? "remote-folder-path-error" : undefined}
            className="rounded-md bg-white/5 px-2 py-1 text-[13px]"
          />
          <p className="text-[11px] text-muted-fg">{t("remote.folder.picker.path_hint")}</p>
          {error && (
            <p id="remote-folder-path-error" role="alert" className="text-xs text-red-300">
              {error}
            </p>
          )}
        </div>
        <div className="mt-4 flex justify-end gap-2">
          <button type="button" onClick={onClose} className="rounded-md border border-line-strong px-3 py-1.5 text-xs hover:bg-white/8">
            {t("remote.folder.picker.cancel")}
          </button>
          <button type="button" disabled={(!typed.trim() && !(onPick && at)) || working} onClick={addTyped} className="rounded-md bg-accent px-3 py-1.5 text-xs font-medium text-white disabled:opacity-50">
            {onPick && !typed.trim() ? t("remote.folder.picker.choose_here") : t(rowAction)}
          </button>
        </div>
      </div>
    </div>
  );
}
