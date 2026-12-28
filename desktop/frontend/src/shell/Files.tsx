import { createContext, lazy, Suspense, useCallback, useContext, useEffect, useLayoutEffect, useReducer, useRef, useState, useSyncExternalStore, type MouseEvent as ReactMouseEvent, type ReactNode } from "react";
import { Clipboard, Events } from "@wailsio/runtime";
import { AlertTriangle, ChevronRight, File, Folder, FolderOpen, LoaderCircle, RefreshCw, Search, X } from "lucide-react";
import { Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Entry, FileContent } from "../models";
import { isImage, isMarkdown, isPDF, langFor } from "../highlight";
import { bufferLocked, draftOf, dropDraft, editable, inTaskWorktree, openingText } from "../editor";
import { onceLoader } from "../chunkLoad";
import { tabKey } from "../tabs";
import { clampReveal, onReveal, peekReveal, pendingReveal, previewScrollTop, requestReveal, watchReveal } from "../reveal";
import { Code, Markdown } from "./Code";
import { ContextMenu } from "./ContextMenu";
import { ErrorBoundary } from "./ErrorBoundary";
import { absPath, baseOf, buildMenu, dirOf, importSummary, menuScope, nameProblem, trashConfirm, type Caps, type Target } from "./fileMenu";
import { hostOf, parseRoot } from "../hosts";
import { fmt, useT } from "../i18n";
import { setPathDrag } from "../composer";
import { errorText as codedErrorText } from "../coded";
import { codedToast, toast, toastError, toasts } from "../toasts";
import { fileWatch } from "../fileWatch";
import { FILES_DRAG_TYPE, moves, normalize, readFilesDrag, refusal, setFilesDrag, transfer, type Move } from "../fileTransfer";
import { reportTransfer } from "../fileTransferReport";
import { remoteGuard, type GuardedAction, type ServersState } from "../servers";
import { isGone, reportGone } from "../worktrees";
import { clear, click, range, toggle, type Selection } from "./files/selection";
import { clipItems, effectOf, feedback, hoverOpener, isCut, withCut, type Clip, type DropEffect, type DropRow } from "./files/treeDrag";

// A row dragged onto the chat composer becomes an @-mention there (a custom
// drag type, apart from the Finder drops this tree imports).
const dragPath = (root: string, path: string, dir: boolean) => (ev: React.DragEvent) => {
  ev.dataTransfer.effectAllowed = "copy";
  setPathDrag(ev.dataTransfer, { root, path, dir });
};

// A binding error as the person reads it, in their language; a worktree that is gone is also reported, so its list refreshes (FR-6).
const errorText = (err: unknown, root: string) => {
  if (isGone(err)) reportGone(root);
  return codedErrorText(err);
};
// The same, as a toast: what an action on the tree reports.
const failed = (err: unknown, root: string) => {
  if (isGone(err)) reportGone(root);
  toastError(err);
};
// A file a tab could not read (a server that dropped, a file gone): said in a
// toast too, so opening one never looks like nothing happened; the text is
// what the tab shows.
const unreadable = (err: unknown, root: string) => {
  failed(err, root);
  return codedErrorText(err);
};

// What the right-click menu is doing to the tree: a name being typed (a new
// file or folder in `dir`, or a row's new name) and the row the menu is on.
type Editing = { kind: "new"; dir: string; isDir: boolean } | { kind: "rename"; path: string; dir: boolean };
type TreeActions = {
  editing: Editing | null;
  menuPath: string | null; // "" is the background, null no menu
  openMenu: (e: ReactMouseEvent, target: Target) => void;
  commit: (name: string) => Promise<string>; // "" when it worked, else why not
  cancel: () => void;
  online: boolean; // false while the root's server is not connected: levels keep their last listing and do not read (D23, FR-34)
  // Rows dragged inside the tree (F19): a row starts one, a row or the background takes the drop into `dir`.
  dragStart: (ev: React.DragEvent, path: string, dir: boolean) => void;
  dragOver: (ev: React.DragEvent, row: DropRow) => void; // row: the row under the pointer, null for the background
  dragEnd: () => void;
  drop: (ev: React.DragEvent, row: DropRow) => void;
  // What a drag in progress is over: the folder it would land in and the effect (null when nothing, or a refused target).
  dropHint: { dir: string; effect: DropEffect } | null;
  cut: (path: string) => boolean; // the row is waiting to be moved by a Paste
  // Multi-selection and the keyboard (F19.3): the selected rows, the row that takes Tab, and which folders are open.
  sel: Selection;
  focus: string;
  setFocus: (path: string) => void;
  rowClick: (ev: ReactMouseEvent, path: string, activate: () => void) => void;
  isOpen: (path: string) => boolean;
  setDirOpen: (path: string, open: boolean) => void;
  reading: (listing: Promise<unknown>) => void; // a level's read in flight, so Refresh spins until the last one settles
};
const TreeCtx = createContext<TreeActions>({
  editing: null,
  menuPath: null,
  openMenu: () => {},
  commit: async () => "",
  cancel: () => {},
  online: true,
  dragStart: () => {},
  dragOver: () => {},
  dragEnd: () => {},
  drop: () => {},
  dropHint: null,
  cut: () => false,
  sel: clear(),
  focus: "",
  setFocus: () => {},
  rowClick: (_ev, _path, activate) => activate(),
  isOpen: () => false,
  setDirOpen: () => {},
  reading: () => {},
});

// The conflict dialog is a chunk of its own (D21): the page pays for it when a name clashes.
const askConflicts: Parameters<typeof transfer>[2] = (conflicts, remote) => import("./files/ConflictDialog").then((m) => m.askConflicts(conflicts, remote));

// The mutating menu actions: each one is refused while the server is offline.
const MUTATING = new Set(["new-file", "new-dir", "paste", "duplicate", "rename", "trash"]);

// The system clipboard: Wails' own (NSPasteboard through Go), then the
// webview's when that fails.
async function copyText(text: string) {
  try {
    await Clipboard.SetText(text);
  } catch {
    await navigator.clipboard.writeText(text);
  }
}

// A name being typed in the tree: Enter confirms, Esc or leaving cancels, a
// name that cannot be used (or that the Go side refuses) shows why and stays.
function NameInput({ initial, siblings, dir, left }: { initial: string; siblings: string[]; dir: boolean; left: number }) {
  const t = useT();
  const { commit, cancel } = useContext(TreeCtx);
  const [value, setValue] = useState(initial);
  const [error, setError] = useState("");
  const input = useRef<HTMLInputElement>(null);
  const busy = useRef(false);
  useEffect(() => {
    const el = input.current;
    if (!el) return;
    el.focus();
    const dot = initial.lastIndexOf(".");
    el.setSelectionRange(0, dot > 0 && !dir ? dot : initial.length); // the name, not its extension
  }, [initial, dir]);
  const submit = async () => {
    if (busy.current) return;
    const problem = nameProblem(value, siblings, initial);
    if (problem) return setError(problem);
    if (value.trim() === initial) return cancel(); // renamed to itself
    busy.current = true;
    const why = await commit(value);
    busy.current = false;
    if (why) setError(why);
  };
  const Icon = dir ? Folder : File;
  return (
    <div style={{ paddingLeft: left }} className="pr-2">
      <div className={`flex h-6 items-center gap-1.5 rounded border bg-bg px-1.5 ${error ? "border-red-400/70" : "border-accent/60"}`}>
        <Icon className={`size-3.5 shrink-0 ${dir ? "text-accent-soft" : "text-muted-fg"}`} strokeWidth={1.75} />
        <input
          ref={input}
          value={value}
          onChange={(e) => {
            setValue(e.target.value);
            setError("");
          }}
          onKeyDown={(e) => {
            if (e.key === "Enter") void submit();
            if (e.key === "Escape") cancel();
          }}
          onBlur={() => !busy.current && cancel()}
          aria-label={initial ? t("files.name.new_label") : t("files.name.label")}
          aria-invalid={!!error}
          className="min-w-0 flex-1 bg-transparent text-[13px] outline-none"
        />
      </div>
      {error && <div className="px-1 pt-0.5 text-2xs text-red-400" role="alert">{error}</div>}
    </div>
  );
}

// What Wails sends when files are dropped from the Finder: the paths, and the
// attributes of the nearest [data-file-drop-target] under the pointer.
type FilesDropped = { files?: string[]; details?: { attributes?: Record<string, string> } | null };

// Files dragged from the Finder onto the tree are copied into the folder under
// the pointer (a file's own folder, or the project's root for the background).
// Wails turns the OS drop into a "files-dropped" event; the dir comes from the
// data-drop-dir of the nearest drop target. How it went is a toast.
function useFileDrop(root: string, onDone: (dir: string) => void, allowed: () => boolean) {
  const allowedRef = useRef(allowed);
  allowedRef.current = allowed;
  useEffect(() => {
    const off = Events.On("files-dropped", (ev: { data: FilesDropped }) => {
      const attrs = ev.data?.details?.attributes;
      const files = ev.data?.files ?? [];
      if (!attrs || attrs["data-drop-root"] !== root || !files.length) return; // not on this tree
      if (!allowedRef.current()) return; // the server is offline: nothing is sent
      const dir = attrs["data-drop-dir"] ?? "";
      Files.Import(root, dir, files).then(
        (res) => {
          const m = importSummary(res);
          toast(m.error ? "warning" : "success", m.text);
          onDone(dir);
        },
        (err) => failed(err, root),
      );
    });
    return () => off();
  }, [root, onDone]);
}

// A folder's tree, each level read when it is opened, under a box that finds
// files by name anywhere below (the Go side walks the folder).
// The last drop: its folder and a counter, so the levels reload and that folder opens.
type Dropped = { dir: string; n: number };

export function FileTree({ root, selected, onOpen, onOpenBrowser, onMoved, servers }: { root: string; selected: string; onOpen: (path: string) => void; onOpenBrowser?: (path: string) => void; onMoved?: (root: string, moves: Move[]) => void; servers?: ServersState }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [found, setFound] = useState<Entry[] | null>(null);
  const q = query.trim();
  const [dropped, setDropped] = useState<Dropped>({ dir: "", n: 0 });
  const onDone = useCallback((dir: string) => setDropped((d) => ({ dir, n: d.n + 1 })), []);
  // Refresh: every level on screen (the root and each open folder) reads again, so what changed outside
  // the app shows; what is open and selected stays. "" is the root, which no folder row opens for.
  const [refreshing, setRefreshing] = useState(false);
  const reads = useRef(0);
  const reading = useCallback((listing: Promise<unknown>) => {
    reads.current++;
    const settled = () => --reads.current === 0 && setRefreshing(false);
    listing.then(settled, settled);
  }, []);
  // Levels start their reads before this runs (children first): none started (a search is showing) ends the spin.
  useEffect(() => {
    if (reads.current === 0) setRefreshing(false);
  }, [dropped.n]);
  // A server that is not connected pauses every action on its root (D23): the tree keeps its last listing and says so.
  const guard = (action: GuardedAction) => (servers ? remoteGuard(action, root, servers) : ({ ok: true } as const));
  const offline = guard("save");
  useFileDrop(root, onDone, () => guard("save").ok);

  // Rows dragged inside the tree (F19). The drag's items are kept here as well: dragover cannot read a payload (D13).
  const dragged = useRef<{ root: string; items: string[] } | null>(null);
  // Transfers a lost connection left pending: each runs, then is dropped, when this root's server is connected again.
  const resumes = useRef<(() => Promise<void>)[]>([]);
  useEffect(() => {
    resumes.current = [];
  }, [root]);
  useEffect(() => {
    if (!offline.ok) return;
    const run = resumes.current;
    resumes.current = [];
    for (const resume of run) resume().catch((err) => failed(err, root));
  }, [offline.ok, root]);

  // The selected rows (F19.3, C13): the ref is what handlers read, so two events in one tick see each other's change.
  const [sel, setSel] = useState<Selection>(clear);
  const selRef = useRef(sel);
  const select = (next: Selection) => {
    selRef.current = next;
    setSel(next);
  };
  // Cut / Copy (F19.3.T2): the rows Paste will send. The ref is what handlers read, like selRef.
  const [clip, setClip] = useState<Clip | null>(null);
  const clipRef = useRef(clip);
  const remember = (next: Clip | null) => {
    clipRef.current = next;
    setClip(next);
  };
  const [focus, setFocus] = useState(""); // the row that takes Tab; "" is the first one
  const [openDirs, setOpenDirs] = useState<ReadonlySet<string>>(new Set());
  const isOpen = useCallback((path: string) => openDirs.has(path), [openDirs]);
  const setDirOpen = useCallback(
    (path: string, open: boolean) =>
      setOpenDirs((cur) => {
        if (cur.has(path) === open) return cur;
        const next = new Set(cur);
        if (open) next.add(path);
        else next.delete(path);
        return next;
      }),
    [],
  );
  // ⌘/Ctrl-click toggles, ⇧-click selects from the anchor over the rows as they are on screen now (D12), a plain click selects one and does what the row does.
  const rowClick = (ev: ReactMouseEvent, path: string, activate: () => void) => {
    (ev.currentTarget as HTMLElement).closest<HTMLElement>("[data-tree-row]")?.focus();
    setFocus(path);
    if (ev.metaKey || ev.ctrlKey) return select(toggle(selRef.current, path));
    if (ev.shiftKey) {
      const rows = (ev.currentTarget as HTMLElement).closest("[role=tree]")?.querySelectorAll<HTMLElement>("[data-tree-row]") ?? [];
      return select(range(selRef.current, path, Array.from(rows, (r) => r.dataset.treeRow ?? "")));
    }
    select(click(path));
    activate();
  };
  // ↑/↓ move the focus through the visible rows, → opens a folder (or steps into it), ← closes it or goes to its parent, Enter opens a file or toggles a folder.
  const treeKey = (ev: React.KeyboardEvent<HTMLElement>) => {
    const target = ev.target as HTMLElement;
    const row = target.closest<HTMLElement>("[data-tree-row]");
    if (!row || target.closest("input")) return;
    const path = row.dataset.treeRow ?? "";
    const dir = row.dataset.treeDir === "true";
    // ⌘X / ⌘C / ⌘V act on the tree that has the focus, never on the window (F19.3.T2).
    if ((ev.metaKey || ev.ctrlKey) && !ev.altKey && !ev.shiftKey) {
      const k = ev.key.toLowerCase();
      if (k === "x" || k === "c") return void (ev.preventDefault(), remember({ root, items: clipItems(selRef.current.paths, path), cut: k === "x" }));
      if (k === "v") return void (ev.preventDefault(), void paste(dir ? path : dirOf(path)));
    }
    if (ev.metaKey || ev.ctrlKey || ev.altKey) return;
    const rows = Array.from(ev.currentTarget.querySelectorAll<HTMLElement>("[data-tree-row]"));
    const i = rows.indexOf(row);
    const level = (el?: HTMLElement) => Number(el?.getAttribute("aria-level") ?? 0);
    const go = (el?: HTMLElement) => {
      if (!el) return;
      ev.preventDefault();
      el.focus();
    };
    switch (ev.key) {
      case "ArrowDown":
        return go(rows[i + 1]);
      case "ArrowUp":
        return go(rows[i - 1]);
      case "ArrowRight":
        if (!dir) return;
        if (!isOpen(path)) return void (ev.preventDefault(), setDirOpen(path, true));
        return go(level(rows[i + 1]) > level(row) ? rows[i + 1] : undefined);
      case "ArrowLeft":
        if (dir && isOpen(path)) return void (ev.preventDefault(), setDirOpen(path, false));
        return go(rows.find((r) => r.dataset.treeRow === dirOf(path) && dirOf(path) !== path));
      case "Enter":
        ev.preventDefault();
        select(click(path));
        return dir ? setDirOpen(path, !isOpen(path)) : onOpen(path);
      case "Escape":
        if (clipRef.current?.cut) return remember(null); // a pending cut is forgotten first; the selection stays
        return select(clear());
    }
  };

  const dragStart = (ev: React.DragEvent, path: string, dir: boolean) => {
    dragPath(root, path, dir)(ev); // the composer's @-mention drag, as before (FR-19)
    // A drag that starts on a selected row carries the whole selection; any other row is the drag, and becomes the selection.
    let items = [path];
    if (selRef.current.paths.has(path)) items = normalize([...selRef.current.paths]);
    else select(click(path));
    ev.dataTransfer.effectAllowed = "copyMove";
    setFilesDrag(ev.dataTransfer, { root, items });
    dragged.current = { root, items };
  };
  // What the drag in progress is over (F19.3.T2, D13): the folder it would land in, the effect, and where the "+" badge follows the pointer.
  const [hint, setHint] = useState<{ dir: string; effect: DropEffect; x: number; y: number } | null>(null);
  const opener = useRef(hoverOpener((path) => setDirOpen(path, true))).current;
  useEffect(() => () => opener.cancel(), [opener]);
  const endDrag = () => {
    opener.cancel();
    setHint(null);
  };
  const dragOver = (ev: React.DragEvent, row: DropRow) => {
    if (!ev.dataTransfer.types.includes(FILES_DRAG_TYPE)) return; // a Finder drop or text: not ours
    if (dragged.current && dragged.current.root !== root) return; // rows of another folder's tree
    ev.preventDefault();
    ev.stopPropagation(); // the row under the pointer answers; the background does not answer again
    // ⌥ is read on every dragover, so pressing or releasing it mid-drag switches copy and move.
    const fb = feedback(dragged.current?.items ?? [], row, !!ev.altKey);
    ev.dataTransfer.dropEffect = fb.dropEffect;
    if (!fb.highlight) {
      opener.over(null);
      return setHint(null);
    }
    opener.over(row?.dir && !isOpen(row.path) ? row.path : null); // a closed folder opens after 1 s of hover
    const copy = fb.effect === "copy";
    const x = copy ? ev.clientX : 0;
    const y = copy ? ev.clientY : 0;
    setHint((cur) => (cur && cur.dir === fb.dir && cur.effect === fb.effect && cur.x === x && cur.y === y ? cur : { dir: fb.dir, effect: fb.effect, x, y }));
  };
  // Sends `paths` into `dir`, copied or moved; true when it was sent (not refused, not offline, not failed).
  const send = async (paths: string[], dir: string, copy: boolean): Promise<boolean> => {
    const g = guard("save");
    if (!g.ok) {
      toasts.push(codedToast("warning", g.code, g.params, `${g.params.server} is offline`));
      return false;
    }
    const items = normalize(paths);
    const why = refusal(items, dir);
    if (why) {
      if (why !== "same_folder") toast("warning", t(`files.refuse.${why}`));
      return false;
    }
    try {
      const out = await transfer(root, { items, dir, copy }, askConflicts, hostOf(root) !== "local");
      const resume = reportTransfer(root, out, copy, { list: (r, rel) => Files.List(r, rel).then((e) => e ?? []), refresh: () => onDone(dir) });
      if (resume) resumes.current.push(resume);
      if ("result" in out) {
        onDone(dir); // every open level reads again (the source's folder too) and the destination opens
        const m = moves(out.result);
        if (m.length) onMoved?.(root, m);
      }
      return true;
    } catch (err) {
      failed(err, root);
      return false;
    }
  };
  const drop = (ev: React.DragEvent, row: DropRow) => {
    if (!ev.dataTransfer.types.includes(FILES_DRAG_TYPE)) return;
    const drag = readFilesDrag(ev.dataTransfer) ?? dragged.current;
    ev.preventDefault();
    ev.stopPropagation(); // the row took it: the background does not take it again
    dragged.current = null;
    endDrag();
    if (!drag || drag.root !== root) return;
    void send(drag.items, feedback([], row, false).dir, effectOf(!!ev.altKey) === "copy"); // the effect at the moment of the drop
  };
  // Paste: what Cut or Copy remembered goes into `into`; a cut is forgotten once it was sent.
  const paste = async (into: string) => {
    const c = clipRef.current;
    if (!c || c.root !== root || !c.items.length) return;
    const sent = await send(c.items, into, !c.cut);
    if (sent && c.cut && clipRef.current === c) remember(null);
  };

  // The right-click menu and what it starts.
  const [caps, setCaps] = useState<Caps>({ reveal: false, trash: false, apps: [] });
  const [menu, setMenu] = useState<{ at: { x: number; y: number }; target: Target } | null>(null);
  const [editing, setEditing] = useState<Editing | null>(null);
  const [confirm, setConfirm] = useState<{ path: string; dir: boolean } | null>(null);
  // What an action reports is a toast: a refusal as a warning, a done as success.
  const flash = (text: string, warn = false) => void toast(warn ? "warning" : "success", text);
  useEffect(() => {
    Files.Capabilities().then((c) => setCaps({ reveal: !!c.reveal, trash: !!c.trash, apps: c.apps ?? [] }), () => {});
  }, []);
  useEffect(() => {
    setMenu(null);
    setEditing(null);
    setConfirm(null);
    select(clear());
    setFocus("");
    setOpenDirs(new Set());
    remember(null);
    setHint(null);
  }, [root]);
  const closeMenu = useCallback(() => setMenu(null), []);
  // A server's folder: Reveal and Open With show why they are this Mac's only.
  const scope = menuScope(root, caps, servers?.servers.find((sv) => sv.id === hostOf(root))?.name);

  const act = async (id: string) => {
    const tg = menu?.target ?? null;
    setMenu(null);
    const refused = MUTATING.has(id) ? guard("save") : null;
    if (refused && !refused.ok) return void toasts.push(codedToast("warning", refused.code, refused.params, `${refused.params.server} is offline`));
    const into = tg ? (tg.dir ? tg.path : dirOf(tg.path)) : ""; // the folder a new item or a paste goes in
    const copied = (r: { path: string; skipped?: string[] | null }) => {
      const n = r.skipped?.length ?? 0;
      flash(n ? t("files.created_skipped", { path: r.path, count: n }) : t("files.created", { path: r.path }));
      onDone(dirOf(r.path));
    };
    try {
      if (id.startsWith("open:")) return await Files.OpenWith(root, tg?.path ?? "", id.slice(5));
      switch (id) {
        case "new-file":
        case "new-dir":
          return setEditing({ kind: "new", dir: into, isDir: id === "new-dir" });
        case "copy":
        case "cut":
          return void (tg && remember({ root, items: clipItems(selRef.current.paths, tg.path), cut: id === "cut" }));
        case "paste":
          return await paste(into);
        case "copy-path":
          return tg && (await copyText(absPath(parseRoot(root).path, tg.path)), flash(t("files.path_copied")));
        case "copy-rel":
          return tg && (await copyText(tg.path), flash(t("files.rel_path_copied")));
        case "duplicate":
          return tg && copied(await Files.Duplicate(root, tg.path));
        case "view":
          return tg && onOpen(tg.path);
        case "browser":
          return tg && onOpenBrowser?.(tg.path);
        case "reveal":
          return await Files.Reveal(root, tg?.path ?? "");
        case "rename":
          return void (tg && setEditing({ kind: "rename", path: tg.path, dir: tg.dir }));
        case "trash":
          return void (tg && setConfirm(tg));
      }
    } catch (err) {
      failed(err, root);
    }
  };

  const commit = async (name: string) => {
    if (!editing) return "";
    try {
      if (editing.kind === "new") {
        const made = await Files.Create(root, editing.dir, name, editing.isDir);
        setEditing(null);
        onDone(editing.dir);
        if (!editing.isDir) onOpen(made);
      } else {
        await Files.Rename(root, editing.path, name);
        setEditing(null);
        onDone(dirOf(editing.path));
      }
      return "";
    } catch (err) {
      return errorText(err, root);
    }
  };
  const trash = async () => {
    const tg = confirm;
    setConfirm(null);
    if (!tg) return;
    try {
      await Files.Trash(root, tg.path);
      flash(t("files.trashed", { name: baseOf(tg.path) }));
      onDone(dirOf(tg.path));
    } catch (err) {
      failed(err, root);
    }
  };
  const actions: TreeActions = {
    editing,
    menuPath: menu ? (menu.target?.path ?? "") : null,
    openMenu: (e, target) => {
      e.preventDefault();
      e.stopPropagation();
      setMenu({ at: { x: e.clientX, y: e.clientY }, target });
    },
    commit,
    cancel: () => setEditing(null),
    online: offline.ok,
    dragStart,
    dragOver,
    dragEnd: endDrag,
    drop,
    dropHint: hint,
    cut: (path) => isCut(clip, root, path),
    sel,
    focus,
    setFocus,
    rowClick,
    isOpen,
    setDirOpen,
    reading,
  };
  useEffect(() => {
    setFound(null);
    if (!q) return;
    let cancelled = false;
    const timer = window.setTimeout(() => {
      Files.Find(root, q).then(
        (e) => !cancelled && setFound(e ?? []),
        () => !cancelled && setFound([]),
      );
    }, 150);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [root, q]);
  useEffect(() => setQuery(""), [root]);

  return (
    <TreeCtx.Provider value={actions}>
    <div
      className="min-h-full text-[13px]"
      data-file-drop-target
      data-drop-root={root}
      data-drop-dir=""
      aria-dropeffect={hint?.dir === "" ? hint.effect : undefined}
      data-drop-hover={hint?.dir === "" ? "true" : undefined}
      onDragOver={(e) => dragOver(e, null)}
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) endDrag(); // the pointer left the tree
      }}
      onDrop={(e) => drop(e, null)}
      onContextMenu={(e) => {
        if ((e.target as HTMLElement).closest("input")) return; // the text field's own menu
        actions.openMenu(e, null);
      }}
    >
      {!offline.ok && (
        <div className="px-3 pt-1.5">
          <span
            role="status"
            data-testid="files-offline"
            title={t("remote.offline.notice", { server: offline.params.server, since: offline.params.since || "—" })}
            className="inline-flex items-center gap-1 rounded border border-yellow-500/30 bg-yellow-500/10 px-1.5 py-0.5 text-2xs text-yellow-200"
          >
            <AlertTriangle className="size-3" />
            {t(`remote.servers.state.${offline.params.state}` as never)}
          </span>
        </div>
      )}
      <div className="sticky top-0 z-10 flex items-center gap-1 bg-card px-2 pt-1 pb-1.5">
        <label className="flex h-7 min-w-0 flex-1 items-center gap-1.5 rounded-md border border-line-strong bg-bg px-2 focus-within:border-accent/60">
          <Search className="size-3.5 shrink-0 text-muted-fg" />
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === "Escape") setQuery("");
              if (e.key === "Enter" && found?.[0]) onOpen(found[0].path);
            }}
            placeholder={t("files.find")}
            aria-label={t("files.find")}
            className="min-w-0 flex-1 bg-transparent text-xs outline-none placeholder:text-muted-fg/70"
          />
          {query && (
            <button type="button" aria-label={t("files.clear")} onClick={() => setQuery("")} className="text-muted-fg hover:text-fg">
              <X className="size-3" />
            </button>
          )}
        </label>
        {/* While the server is offline nothing can be read: the button says why, as the chip above does. */}
        <button
          type="button"
          aria-label={t("files.refresh")}
          aria-busy={refreshing}
          title={offline.ok ? t("files.refresh") : t("remote.offline.notice", { server: offline.params.server, since: offline.params.since || "—" })}
          disabled={!offline.ok || refreshing}
          onClick={() => {
            setRefreshing(true);
            onDone("");
          }}
          className="flex size-7 shrink-0 items-center justify-center rounded-md text-muted-fg transition-colors hover:bg-white/8 hover:text-fg disabled:opacity-50 disabled:hover:bg-transparent disabled:hover:text-muted-fg"
        >
          <RefreshCw className={`size-3.5 ${refreshing ? "animate-spin" : ""}`} strokeWidth={1.75} aria-hidden />
        </button>
      </div>
      {!q ? (
        <div className="pb-1" role="tree" aria-label={t("files.tree.label")} aria-multiselectable="true" onKeyDown={treeKey}>
          <Level root={root} rel="" depth={0} selected={selected} onOpen={onOpen} dropped={dropped} />
        </div>
      ) : found === null ? (
        <div className="px-3 py-1">
          <LoaderCircle className="size-3 animate-spin text-muted-fg" />
        </div>
      ) : found.length === 0 ? (
        <div className="px-3 py-2 text-xs text-muted-fg">{t("files.no_match", { query: q })}</div>
      ) : (
        <ul className="pb-1">
          {found.map((e) => {
            const dir = e.path.slice(0, e.path.length - e.name.length).replace(/\/$/, "");
            return (
              <li key={e.path}>
                <button
                  type="button"
                  onClick={() => onOpen(e.path)}
                  onContextMenu={(ev) => actions.openMenu(ev, { path: e.path, dir: false })}
                  draggable
                  onDragStart={dragPath(root, e.path, false)}
                  title={e.path}
                  className={`flex h-6 w-full items-center gap-1.5 px-2 text-left ${actions.menuPath === e.path ? "bg-white/10" : ""} ${selected === e.path ? "bg-sidebar-accent text-fg" : "text-fg/80 hover:bg-white/5"}`}
                >
                  <File className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
                  <span className="shrink-0">
                    <Highlight text={e.name} q={q} />
                  </span>
                  {dir && <span className="min-w-0 truncate text-2xs text-muted-fg/70">{dir}</span>}
                </button>
              </li>
            );
          })}
          {found.length >= 200 && <li className="px-3 py-1 text-2xs text-muted-fg">{t("files.first_matches", { count: 200 })}</li>}
        </ul>
      )}
      {/* No role="status": the offline chip owns that role, and a second one would be ambiguous. */}
      <div aria-live="polite" aria-atomic="true" className="sr-only" data-testid="files-selection">
        {sel.paths.size > 0 ? t("files.tree.selected", { count: sel.paths.size }) : ""}
      </div>
      {hint?.effect === "copy" && (
        // The "+" that says this drop copies; it follows the pointer.
        <span aria-hidden="true" data-testid="drop-copy-badge" style={{ position: "fixed", left: hint.x + 12, top: hint.y + 12 }} className="pointer-events-none z-50 flex size-4 items-center justify-center rounded-full bg-accent text-[11px] leading-none font-bold text-white shadow">
          +
        </span>
      )}
      {menu && <ContextMenu at={menu.at} items={withCut(buildMenu(menu.target, scope.caps, !!clip && clip.root === root, scope.remote), t("files.menu.cut"))} onPick={(id) => void act(id)} onClose={closeMenu} />}
      {confirm && <ConfirmTrash path={confirm.path} dir={confirm.dir} server={scope.remote?.server} onConfirm={() => void trash()} onCancel={() => setConfirm(null)} />}
    </div>
    </TreeCtx.Provider>
  );
}

// Asks before a file or folder goes to the Trash, or to server's trash.
function ConfirmTrash({ path, dir, server, onConfirm, onCancel }: { path: string; dir: boolean; server?: string; onConfirm: () => void; onCancel: () => void }) {
  const t = useT();
  const ask = server
    ? trashConfirm(path, server)
    : { title: t("files.trash_confirm.title", { name: baseOf(path) }), body: dir ? t("files.trash_confirm.folder") : t("files.trash_confirm.file"), action: t("files.menu.trash") };
  return <ConfirmDialog {...ask} onConfirm={onConfirm} onCancel={onCancel} />;
}

// Asks before a file tab with unsaved changes is closed.
export function ConfirmDiscard({ name, onConfirm, onCancel }: { name: string; onConfirm: () => void; onCancel: () => void }) {
  const t = useT();
  return <ConfirmDialog title={t("files.editor.discard_title", { name })} body={t("files.editor.discard_body")} action={t("files.editor.discard")} onConfirm={onConfirm} onCancel={onCancel} />;
}

// A destructive action's confirmation: Cancel has the focus, Esc cancels.
function ConfirmDialog({ title, body, action, onConfirm, onCancel }: { title: string; body: string; action: string; onConfirm: () => void; onCancel: () => void }) {
  const t = useT();
  useEffect(() => {
    const esc = (e: KeyboardEvent) => e.key === "Escape" && onCancel();
    window.addEventListener("keydown", esc);
    return () => window.removeEventListener("keydown", esc);
  }, [onCancel]);
  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center bg-black/50" onMouseDown={onCancel}>
      <div role="alertdialog" aria-modal="true" aria-label={action} onMouseDown={(e) => e.stopPropagation()} className="w-80 rounded-lg border border-line-strong bg-sidebar p-4 shadow-xl shadow-black/50">
        <div className="text-sm font-medium">{title}</div>
        <p className="mt-1 text-xs text-muted-fg">{body}</p>
        <div className="mt-4 flex justify-end gap-2 text-xs">
          <button type="button" autoFocus onClick={onCancel} className="rounded-md border border-line-strong px-3 py-1 hover:bg-white/5">
            {t("common.cancel")}
          </button>
          <button type="button" onClick={onConfirm} className="rounded-md bg-red-500/90 px-3 py-1 text-white hover:bg-red-500">
            {action}
          </button>
        </div>
      </div>
    </div>
  );
}

// The name with the part that matched in the accent.
function Highlight({ text, q }: { text: string; q: string }) {
  const i = text.toLowerCase().indexOf(q.toLowerCase());
  if (i < 0) return <>{text}</>;
  return (
    <>
      {text.slice(0, i)}
      <span className="text-accent-soft">{text.slice(i, i + q.length)}</span>
      {text.slice(i + q.length)}
    </>
  );
}

const sameEntries = (a: Entry[], b: Entry[]) => a.length === b.length && a.every((e, i) => e.path === b[i].path && e.name === b[i].name && e.dir === b[i].dir);

function Level({ root, rel, depth, selected, onOpen, dropped }: { root: string; rel: string; depth: number; selected: string; onOpen: (path: string) => void; dropped: Dropped }) {
  const [entries, setEntries] = useState<Entry[] | null>(null);
  const [error, setError] = useState("");
  const { editing, menuPath, openMenu, online, dragStart, dragOver, dragEnd, drop, cut, sel, focus, setFocus, rowClick, reading } = useContext(TreeCtx);
  const t = useT();
  useEffect(() => setEntries(null), [root, rel]);
  // Reads can finish out of order: one that started before the listing on screen is dropped.
  const started = useRef(0);
  const shown = useRef(0);
  const read = useCallback(
    (failed: (err: unknown) => void, live: () => boolean) => {
      const n = ++started.current;
      const newer = () => live() && n > shown.current;
      const listing = Files.List(root, rel);
      listing.then(
        (e) => {
          if (!newer()) return;
          shown.current = n;
          setError("");
          // The same listing keeps the old array, so nothing renders again.
          setEntries((old) => (old && sameEntries(old, e ?? []) ? old : (e ?? [])));
        },
        (err) => newer() && failed(err),
      );
      return listing;
    },
    [root, rel],
  );
  // Reads again after a drop or a Refresh, without the spinner, so the tree does not blink.
  // While the server is offline nothing is read: the last listing stays, and a read when it connects again refreshes it.
  useEffect(() => {
    if (!online) return;
    let cancelled = false;
    reading(read((err) => setError(errorText(err, root)), () => !cancelled));
    return () => {
      cancelled = true;
    };
  }, [root, read, dropped.n, online, reading]);
  // A row that had the focus and is no longer listed would leave the tree with no row in the Tab order.
  useEffect(() => {
    const prefix = rel ? `${rel}/` : "";
    if (!entries || !focus.startsWith(prefix)) return;
    const name = focus.slice(prefix.length).split("/")[0];
    if (name && !entries.some((e) => e.name === name)) setFocus("");
  }, [entries]); // eslint-disable-line react-hooks/exhaustive-deps -- only a new listing can remove the row
  // A change on disk lists this folder again, saying nothing: a failure keeps the listing on screen.
  useEffect(() => {
    if (!online) return;
    let cancelled = false;
    const stop = fileWatch.watchDir(root, rel, () => void read(() => {}, () => !cancelled));
    return () => {
      cancelled = true;
      stop();
    };
  }, [root, rel, read, online]);
  const pad = { paddingLeft: 8 + depth * 12 };
  if (!entries && !online) return null; // never listed before the server went away
  if (error && online) return <div className="truncate py-1 text-2xs text-red-400" style={pad} title={error}>{error}</div>;
  if (!entries) return <div className="py-1" style={pad}><LoaderCircle className="size-3 animate-spin text-muted-fg" /></div>;
  const adding = editing?.kind === "new" && editing.dir === rel ? editing : null;
  if (!entries.length && depth === 0 && !adding) return <div className="px-3 py-2 text-xs text-muted-fg">{t("files.empty_folder")}</div>;
  return (
    <>
      {adding && <NameInput initial="" siblings={entries.map((x) => x.name)} dir={adding.isDir} left={8 + depth * 12 + 14} />}
      {entries.map((e, i) => (e.dir ? <Dir key={e.path} entry={e} root={root} depth={depth} selected={selected} onOpen={onOpen} dropped={dropped} siblings={entries.map((x) => x.name)} first={depth === 0 && i === 0} /> : editing?.kind === "rename" && editing.path === e.path ? (
        <NameInput key={e.path} initial={e.name} siblings={entries.map((x) => x.name)} dir={false} left={8 + depth * 12 + 14} />
      ) : (
        // The treeitem is the row (selection, roving focus); the button inside keeps the click, the drag and the drop.
        <div
          key={e.path}
          role="treeitem"
          data-tree-row={e.path}
          aria-selected={sel.paths.has(e.path)}
          aria-level={depth + 1}
          data-cut={cut(e.path) ? "true" : undefined}
          tabIndex={focus === e.path || (!focus && depth === 0 && i === 0) ? 0 : -1}
          onFocus={(ev) => ev.target === ev.currentTarget && setFocus(e.path)}
          className={`outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-accent/60 ${cut(e.path) ? "opacity-50" : ""}`}
        >
          <button
            type="button"
            tabIndex={-1}
            onClick={(ev) => rowClick(ev, e.path, () => onOpen(e.path))}
            onContextMenu={(ev) => openMenu(ev, { path: e.path, dir: false })}
            draggable
            onDragStart={(ev) => dragStart(ev, e.path, false)}
            onDragEnd={dragEnd}
            onDragOver={(ev) => dragOver(ev, { path: e.path, dir: false })}
            onDrop={(ev) => drop(ev, { path: e.path, dir: false })} // a file takes the drop for its folder
            title={e.path}
            data-file-drop-target
            data-drop-root={root}
            data-drop-dir={rel}
            className={`flex h-6 w-full items-center gap-1.5 pr-2 text-left ${selected === e.path ? "bg-sidebar-accent text-fg" : sel.paths.has(e.path) ? "bg-accent/20 text-fg" : menuPath === e.path ? "bg-white/10 text-fg" : "text-fg/80 hover:bg-white/5"}`}
            style={{ paddingLeft: 8 + depth * 12 + 14 }}
          >
            <File className="size-3.5 shrink-0 text-muted-fg" strokeWidth={1.75} />
            <span className="truncate">{e.name}</span>
          </button>
        </div>
      )))}
    </>
  );
}

function Dir({ entry, root, depth, selected, onOpen, dropped, siblings, first }: { entry: Entry; root: string; depth: number; selected: string; onOpen: (path: string) => void; dropped: Dropped; siblings: string[]; first: boolean }) {
  const { editing, menuPath, openMenu, dragStart, dragOver, dragEnd, drop, dropHint, cut, sel, focus, setFocus, rowClick, isOpen, setDirOpen } = useContext(TreeCtx);
  const open = isOpen(entry.path);
  const over = dropHint?.dir === entry.path ? dropHint.effect : null; // the folder a drag in progress would land in, and how
  useEffect(() => {
    if (dropped.n && dropped.dir === entry.path) setDirOpen(entry.path, true); // show what was dropped in
  }, [dropped, entry.path, setDirOpen]);
  useEffect(() => {
    if (editing?.kind === "new" && editing.dir === entry.path) setDirOpen(entry.path, true); // where the new name is typed
  }, [editing, entry.path, setDirOpen]);
  const renaming = editing?.kind === "rename" && editing.path === entry.path;
  return (
    <>
      {renaming ? (
        <NameInput initial={entry.name} siblings={siblings} dir left={8 + depth * 12 + 14} />
      ) : (
      <div
        role="treeitem"
        data-tree-row={entry.path}
        data-tree-dir="true"
        aria-selected={sel.paths.has(entry.path)}
        aria-expanded={open}
        aria-level={depth + 1}
        aria-dropeffect={over ?? undefined}
        data-cut={cut(entry.path) ? "true" : undefined}
        tabIndex={focus === entry.path || (!focus && first) ? 0 : -1}
        onFocus={(ev) => ev.target === ev.currentTarget && setFocus(entry.path)}
        className={`outline-none focus-visible:ring-1 focus-visible:ring-inset focus-visible:ring-accent/60 ${over ? "bg-accent/25 outline outline-1 -outline-offset-1 outline-accent" : ""} ${cut(entry.path) ? "opacity-50" : ""}`}
      >
        <button
          type="button"
          tabIndex={-1}
          onClick={(ev) => rowClick(ev, entry.path, () => setDirOpen(entry.path, !open))}
          onContextMenu={(ev) => openMenu(ev, { path: entry.path, dir: true })}
          draggable
          onDragStart={(ev) => dragStart(ev, entry.path, true)}
          onDragEnd={dragEnd}
          onDragOver={(ev) => dragOver(ev, { path: entry.path, dir: true })}
          onDrop={(ev) => drop(ev, { path: entry.path, dir: true })}
          data-file-drop-target
          data-drop-root={root}
          data-drop-dir={entry.path}
          className={`flex h-6 w-full items-center gap-1 pr-2 text-left text-fg/85 hover:bg-white/5 ${sel.paths.has(entry.path) ? "bg-accent/20" : menuPath === entry.path ? "bg-white/10" : ""}`}
          style={{ paddingLeft: 8 + depth * 12 }}
        >
          <ChevronRight className={`size-3 shrink-0 text-muted-fg transition-transform ${open ? "rotate-90" : ""}`} />
          {open ? <FolderOpen className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} /> : <Folder className="size-3.5 shrink-0 text-accent-soft" strokeWidth={1.75} />}
          <span className="truncate">{entry.name}</span>
        </button>
      </div>
      )}
      {open && <Level root={root} rel={entry.path} depth={depth + 1} selected={selected} onOpen={onOpen} dropped={dropped} />}
    </>
  );
}

// A file, read-only: markdown as a reader (or its source), code highlighted
// with line numbers.
export function FileView({ root, path, onOpenFile, servers }: { root: string; path: string; onOpenFile: (path: string) => void; servers?: ServersState }) {
  if (isImage(path)) return <ImageView root={root} path={path} reachable={!servers || !bufferLocked(root, servers)} />;
  if (isPDF(path)) return <PDFView root={root} path={path} />;
  // One view per file: the next tab's file must not open with the text of the one before.
  return <TextView key={tabKey({ kind: "file", root, path })} root={root} path={path} onOpenFile={onOpenFile} servers={servers} />;
}

type Shown<T> = {
  root: string;
  path: string;
  reachable: boolean; // on this Mac, or on a server that is connected
  shown: boolean; // the first read has answered, so there is something to keep fresh
  unread?: boolean; // that read failed, and what is shown stands for the file
  held: () => string; // the version shown now, "" when it has none; it may not throw (fileWatch.ts)
  read: () => PromiseLike<T>;
  take: (t: T) => void;
  failed?: (err: unknown) => void; // the read of an unread file whose root is back
  gone?: (gone: boolean) => void;
};

// Keeps what a tab shows of a file as the disk has it, while its root can be
// reached: when fileWatch.ts says that it changed, it is read again, one read
// at a time, and what is shown stays until the answer. A read that fails
// changes nothing: the poller says "changed" again until held() is the version
// on disk. Returns how to register again.
//
// The poller goes by the stamp alone when held() is "" (an image, a file over
// 1 MiB), and that has two limits, both accepted: a change between the first
// read and the first stamp, two seconds later at most, shows with the next
// one, and so does a change whose read failed.
function useFresh<T>(s: Shown<T>): () => void {
  const { root, path, reachable, shown, unread = false } = s;
  const now = useRef(s);
  now.current = s;
  const away = useRef(false); // the root was out of reach since the last read
  const [turn, setTurn] = useState(0);
  const again = useCallback(() => setTurn((n) => n + 1), []);
  useEffect(() => {
    if (!reachable) return void (away.current = true);
    const back = away.current;
    if (!shown || (unread && !back)) return;
    away.current = false;
    let live = true;
    // An answer is of no use once a save has moved the version shown.
    const load = () => {
      const had = now.current.held();
      return now.current.read().then((t) => live && now.current.held() === had && now.current.take(t));
    };
    if (back && !now.current.held()) {
      // Nothing tells whether it changed while the root was away: it is read before it is followed.
      load().then(again, (err) => live && (unread ? now.current.failed?.(err) : again()));
      return () => void (live = false);
    }
    let reading = false;
    let told = false; // again, while it was reading
    const refresh = () => {
      if (reading) return void (told = true);
      reading = true;
      const done = () => {
        reading = false;
        if (live && told) refresh();
      };
      told = false;
      load().then(done, done);
    };
    now.current.gone?.(false); // a new registration hears it anew
    const stop = fileWatch.watchFile(root, path, () => now.current.held(), (what) => {
      now.current.gone?.(what === "gone");
      if (what === "changed") refresh();
    });
    return () => {
      live = false;
      stop();
    };
  }, [root, path, reachable, shown, unread, turn, again]);
  return again;
}

// A PDF in the webview's own viewer (WebKit's: pages, zoom, text selection).
// It does not follow the disk: a new URL would lose the page it is on.
// ponytail: the data URL becomes a blob URL, which WebKit frames where it may
// refuse a data: one; pdf.js only if a platform's webview cannot show PDFs.
function PDFView({ root, path }: { root: string; path: string }) {
  const [url, setURL] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    let blobURL = "";
    let cancelled = false;
    setURL("");
    setError("");
    Files.Image(root, path)
      .then((data) => fetch(data))
      .then((res) => res.blob())
      .then((blob) => {
        if (cancelled) return;
        blobURL = URL.createObjectURL(new Blob([blob], { type: "application/pdf" }));
        setURL(blobURL);
      })
      .catch((err) => !cancelled && setError(unreadable(err, root)));
    return () => {
      cancelled = true;
      if (blobURL) URL.revokeObjectURL(blobURL);
    };
  }, [root, path]);
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!url) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  return <iframe src={url} title={path} className="size-full border-0 bg-[#525659]" />;
}

// An image on a checkerboard (so transparency shows), fit to the pane;
// click for its actual size. An SVG is an <img> too: its scripts never run.
// One that changes on disk stays until the new one is in, at the same zoom.
function ImageView({ root, path, reachable }: { root: string; path: string; reachable: boolean }) {
  const [src, setSrc] = useState("");
  const [error, setError] = useState("");
  const [size, setSize] = useState<{ w: number; h: number } | null>(null);
  const [actual, setActual] = useState(false);
  const t = useT();
  useEffect(() => {
    setSrc("");
    setError("");
    setSize(null);
    let current = true;
    Files.Image(root, path).then(
      (data) => current && setSrc(data),
      (err) => current && setError(unreadable(err, root)),
    );
    return () => void (current = false);
  }, [root, path]);
  useFresh({ root, path, reachable, shown: !!src, held: () => "", read: () => Files.Image(root, path), take: setSrc });
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!src) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  return (
    <div className="flex h-full flex-col">
      <div className="flex shrink-0 items-center gap-3 border-b border-line px-4 py-1.5 text-2xs text-muted-fg">
        {size && <span className="tabular-nums">{size.w} × {size.h}</span>}
        <button type="button" onClick={() => setActual(!actual)} className="ml-auto hover:text-fg">
          {actual ? t("files.image.fit") : t("files.image.actual")}
        </button>
      </div>
      <div
        className={`min-h-0 flex-1 overflow-auto p-6 ${actual ? "" : "flex items-center justify-center"}`}
        style={{ backgroundImage: "repeating-conic-gradient(#1a1a1a 0% 25%, #121212 0% 50%)", backgroundSize: "16px 16px" }}
      >
        <img
          src={src}
          alt={path}
          onLoad={(e) => setSize({ w: e.currentTarget.naturalWidth, h: e.currentTarget.naturalHeight })}
          onClick={() => setActual(!actual)}
          className={actual ? "max-w-none cursor-zoom-out" : "max-h-full max-w-full cursor-zoom-in object-contain"}
          style={{ imageRendering: size && size.w <= 64 ? "pixelated" : "auto", minWidth: size && size.w <= 64 && !actual ? 128 : undefined }}
        />
      </div>
    </div>
  );
}

// The editor pulls in Monaco (a few MB), so it is a chunk of its own, not part
// of the window's: fetched in the background once the window is idle
// (prefetchEditor, from App), else the first time a file is edited. The
// prefetch and lazy() share one load.
const loadEditor = onceLoader(() => import("./FileEditor"));
// A rejected lazy() stays rejected, so a failed one swaps itself for a new
// one: the next render (Retry, or another file opened) loads again.
const editorLazy = () =>
  lazy(() =>
    loadEditor().catch((err: unknown) => {
      FileEditor = editorLazy();
      throw err;
    }),
  );
let FileEditor = editorLazy();

// A failed prefetch is left for the first open to show: loadEditor forgets
// it, so that open loads again.
export function prefetchEditor() {
  loadEditor().catch(() => {});
}

// The file's text, read-only, while the editor loads or after it failed to:
// laid out as FileEditor is (its header bar, 12px/20px mono, numbered lines,
// the editor's background), so Monaco replaces it without a jump. It starts
// from the same text Monaco will, the unsaved draft if there is one.
function EditorPreview({ root, path, text, toolbar, failed, onRetry }: { root: string; path: string; text: string; toolbar?: ReactNode; failed?: string; onRetry?: () => void }) {
  const t = useT();
  const key = tabKey({ kind: "file", root, path });
  const dirty = !!draftOf(key);
  const scroller = useRef<HTMLDivElement>(null);
  // A pending reveal (a search result): scroll to its line and mark it, with
  // Monaco's metrics. It is only peeked: Monaco takes it when its chunk arrives.
  // Each request is a new pending reveal, so a second result in the same file
  // (even a line shown before) moves the preview again.
  const watch = useCallback((fn: () => void) => watchReveal(key, fn), [key]);
  const request = useSyncExternalStore(watch, () => pendingReveal(key));
  useLayoutEffect(() => {
    const box = scroller.current;
    if (!box || !request) return;
    const lines = text.split("\n");
    const line = clampReveal(request.reveal, lines.length, (l) => lines[l - 1].length).line;
    box.scrollTop = previewScrollTop(line, 20, box.clientHeight, 8);
    const el = box.querySelectorAll<HTMLElement>(".line")[line - 1];
    if (!el) return;
    el.setAttribute("data-revealed", "");
    el.style.backgroundColor = "rgba(250, 204, 21, 0.15)";
    return () => {
      el.removeAttribute("data-revealed");
      el.style.backgroundColor = "";
    };
  }, [text, request]);
  return (
    <div className="flex h-full flex-col">
      <div className="flex h-8 shrink-0 items-center gap-2 border-b border-line px-3 text-2xs text-muted-fg">
        <span className="min-w-0 truncate" title={path}>{path}</span>
        {dirty && <span className="size-1.5 shrink-0 rounded-full bg-fg/80" aria-label={t("files.editor.unsaved")} title={t("files.editor.unsaved")} />}
        {failed ? (
          <span>{t("files.editor.read_only")}</span>
        ) : (
          <span className="flex items-center gap-1" role="status"><LoaderCircle className="size-3 animate-spin" />{t("files.editor.loading")}</span>
        )}
        {inTaskWorktree(root, path) && <span className="flex items-center gap-1 text-yellow-500/90" title={t("files.editor.worktree")}><AlertTriangle className="size-3" />{t("files.editor.worktree_short")}</span>}
        <div className="ml-auto">{toolbar}</div>
      </div>
      {failed && (
        <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-red-500/30 bg-red-500/10 px-3 py-1.5 text-xs text-red-300">
          <AlertTriangle className="size-3.5 shrink-0" />
          <span className="min-w-0 flex-1 select-text">{t("files.editor.load_failed", { error: failed })}</span>
          <button type="button" onClick={onRetry} className="shrink-0 rounded-md border border-line-strong px-2 py-0.5 text-fg hover:bg-white/10">
            {t("common.retry")}
          </button>
        </div>
      )}
      {/* pt-2: Monaco's padding.top. The trailing newline stays: Monaco shows that empty last line too. */}
      <div ref={scroller} className="min-h-0 flex-1 overflow-auto bg-bg pt-2 select-text">
        <Code code={text} lang={null} numbered />
      </div>
    </div>
  );
}

// A line above a file's text about the file on disk.
function Notice({ text }: { text: string }) {
  return (
    <div role="alert" className="flex shrink-0 items-center gap-2 border-b border-yellow-500/30 bg-yellow-500/10 px-3 py-1.5 text-xs text-yellow-200">
      <AlertTriangle className="size-3.5 shrink-0" />
      <span className="min-w-0 flex-1 select-text">{text}</span>
    </div>
  );
}

// A text file: in the editor when it was sent whole; markdown opens on its
// reader with a toggle to the editor; a binary or truncated file is a
// read-only view, highlighted by shiki. Unsaved text always shows in the
// editor: when the file cannot (it does not read, or is binary or truncated
// now), an empty one stands for it and a line above says why. Saving then goes
// by the draft's own version, so the file on disk is not replaced unasked.
// The file is the disk's as it changes (useFresh); what that means for the
// text in the editor is the editor's to say. One that did not read because its
// server was away is read once the server is back.
function TextView({ root, path, onOpenFile, servers }: { root: string; path: string; onOpenFile: (path: string) => void; servers?: ServersState }) {
  const [file, setFile] = useState<FileContent | null>(null);
  const [error, setError] = useState("");
  const [draftOnly, setDraftOnly] = useState<{ error?: string } | null>(null); // the file stands for one that cannot be shown; error: it did not read
  const [source, setSource] = useState(false);
  const [gone, setGone] = useState(false); // deleted since it was read
  const [reads, readAgain] = useReducer((n: number) => n + 1, 0);
  // The version last read or saved, known before the next render: the poller can ask in between.
  const held = useRef("");
  const t = useT();
  const key = tabKey({ kind: "file", root, path });
  const md = isMarkdown(path);
  const showDraft = (why: { error?: string }) => {
    setFile({ text: "", binary: false, truncated: false, size: 0, version: "" });
    setDraftOnly(why);
    setSource(true);
  };
  const take = (f: FileContent) => {
    held.current = f.version;
    setDraftOnly(null);
    setFile(f);
  };
  // A reveal pending when the file opens means the source (it has the line), not the reader.
  useEffect(() => {
    let current = true;
    setFile(null);
    setError("");
    setDraftOnly(null);
    setSource(peekReveal(key) !== undefined);
    Files.Read(root, path).then(
      (f) => {
        if (!current) return;
        if (editable(f) && draftOf(key)?.text === f.text) dropDraft(key); // saved just before the app ended
        take(f);
      },
      (err) => {
        if (!current) return;
        if (draftOf(key)) showDraft({ error: errorText(err, root) });
        else setError(unreadable(err, root));
      },
    );
    return () => void (current = false);
  }, [root, path, reads]);
  // The draft shown in place of the file can go before its editor is there: its
  // save has landed by then, so there is a file to read.
  useEffect(() => {
    if (draftOnly && !draftOf(key)) readAgain();
  }, [draftOnly, key]);
  // A reveal for a markdown file open on its reader: switch to the source, which takes it.
  useEffect(() => {
    if (!md || source) return;
    const off = onReveal(key, (r) => {
      off();
      requestReveal(key, r);
      setSource(true);
    });
    return off;
  }, [md, source, key]);
  const follow = useFresh({
    root,
    path,
    reachable: !servers || !bufferLocked(root, servers),
    shown: !!file,
    unread: draftOnly?.error !== undefined,
    held: () => held.current,
    read: () => Files.Read(root, path),
    take,
    failed: (err) => setDraftOnly({ error: errorText(err, root) }),
    gone: setGone,
  });
  const onDisk = useCallback(
    (text: string, version: string) => {
      held.current = version;
      setFile((f) => f && { ...f, text, version, size: new Blob([text]).size });
      setDraftOnly(null);
      setGone(false);
      // The stamp the poller keeps may be of a change that came after this
      // save and was read before its answer: it would not ask again by itself.
      follow();
    },
    [follow],
  );
  // Asked here and not when the read answers: a key may have come since.
  if (file && !editable(file) && draftOf(key)) showDraft({});
  if (error) return <div className="p-6 text-sm text-red-400 select-text">{error}</div>;
  if (!file) return <div className="p-6"><LoaderCircle className="size-4 animate-spin text-muted-fg" /></div>;
  if (file.binary) return <div className="p-6 text-sm text-muted-fg">{t("files.binary", { size: fmt.number(file.size) })}</div>;
  const toggle = md && (
    <div className="flex rounded-md border border-line-strong bg-card p-0.5 text-2xs">
      {([false, true] as const).map((isSource) => (
        <button
          key={String(isSource)}
          type="button"
          onClick={() => setSource(isSource)}
          className={`rounded px-2 py-0.5 ${source === isSource ? "bg-muted text-fg" : "text-muted-fg hover:text-fg"}`}
        >
          {isSource ? t("files.source") : t("files.preview")}
        </button>
      ))}
    </div>
  );
  if (editable(file) && (!md || source)) {
    // The text shows at once; Monaco takes its place once its chunk is in.
    const preview = { root, path, text: openingText(tabKey({ kind: "file", root, path }), file.text), toolbar: toggle || undefined };
    return (
      <div className="flex h-full flex-col">
        {draftOnly && !gone && <Notice text={draftOnly.error ?? t("files.editor.draft_only")} />}
        <div className="min-h-0 flex-1">
          <ErrorBoundary fallback={(err, reset) => <EditorPreview {...preview} failed={errorText(err, root)} onRetry={reset} />}>
            <Suspense fallback={<EditorPreview {...preview} />}>
              <FileEditor root={root} path={path} file={file} gone={gone} toolbar={toggle || undefined} onDisk={onDisk} servers={servers} />
            </Suspense>
          </ErrorBoundary>
        </div>
      </div>
    );
  }
  // The reader shows the unsaved text when there is some.
  const text = (md && !source && draftOf(tabKey({ kind: "file", root, path }))?.text) || file.text;
  return (
    <div className="flex h-full flex-col">
      {gone && <Notice text={t(draftOf(key) ? "files.editor.gone_unsaved" : "files.editor.gone")} />}
      <div className="relative min-h-0 flex-1 overflow-auto select-text">
        {md && <div className="sticky top-0 z-10 flex justify-end px-4 pt-3">{toggle}</div>}
        {md && !source ? (
          <div className="mx-auto max-w-3xl px-8 pb-10">
            <Markdown text={text} file={path} onOpenFile={onOpenFile} />
          </div>
        ) : (
          <div className="py-3 pr-6">
            <Code code={file.text.replace(/\n$/, "")} lang={md ? "markdown" : langFor(path)} numbered />
          </div>
        )}
        {file.truncated && <div className="px-4 py-2 text-xs text-muted-fg">{t("files.truncated", { size: fmt.number(file.size) })} {t("files.editor.read_only")}.</div>}
      </div>
    </div>
  );
}
