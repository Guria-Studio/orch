import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { Search } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { toastError } from "../toasts";
import { refusalText, scopeRefusal } from "../gitStatus";
import { hostOf, scopeLabel } from "../hosts";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { buildIndex, cachedIndex, markAllStale, rankPaths, storeIndex, type PathIndex } from "../quickOpen";
import type { Tab } from "../tabs";

const baseName = (root: string) => root.split("/").filter(Boolean).pop() ?? root;

// ⌘P: the files of one scope (a folder or a task worktree). The ranking and the
// per-root cache live in src/quickOpen.ts; this is only the keyboard, the focus
// and the notices. Nothing from Monaco is imported here (NFR-5).
export function QuickOpen({
  root,
  label,
  servers = [],
  onOpen,
  onClose,
}: {
  root: string;
  /** Known servers, to name a remote scope `devbox: /srv/app`. */
  servers?: readonly ServerInfo[];
  /** The scope's name for people (worktree label); the folder's name when absent. */
  label?: string;
  onOpen: (t: Tab) => void;
  onClose: () => void;
}) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [selected, setSelected] = useState(0);
  // A cached index renders at once; the listing below re-validates it.
  const [index, setIndex] = useState<PathIndex | undefined>(() => (root ? cachedIndex(root) : undefined));
  const [failed, setFailed] = useState(false); // the listing failed: said in a toast, nothing to wait for
  const listRef = useRef<HTMLUListElement>(null);

  // Whoever had focus (a Monaco editor, say) gets it back when the overlay closes.
  const [opener] = useState(() => document.activeElement);
  useEffect(
    () => () => {
      if (opener instanceof HTMLElement && opener.isConnected) opener.focus();
    },
    [opener],
  );

  // An offline server's scope shows the message and lists nothing (FR-33); the
  // listing runs again when the server's state flips back.
  const refusal = root ? scopeRefusal("quickOpen", root, { servers: [...servers] }) : null;
  const refused = refusal !== null;

  const load = useCallback(() => {
    if (!root || refused) return () => {};
    let live = true;
    Search.Paths(root).then(
      (list) => {
        const ix = buildIndex(root, list);
        storeIndex(ix);
        if (live) {
          setIndex(ix);
          setFailed(false);
        }
      },
      (err) => live && (setFailed(true), toastError(err)),
    );
    return () => {
      live = false;
    };
  }, [root, refused]);

  useEffect(() => load(), [load]);

  // A window focus means the folder may have changed: the kept indexes are stale,
  // and the one on screen is listed again.
  useEffect(() => {
    let stop = () => {};
    const onFocus = () => {
      markAllStale();
      stop();
      stop = load();
    };
    window.addEventListener("focus", onFocus);
    return () => {
      window.removeEventListener("focus", onFocus);
      stop();
    };
  }, [load]);

  const hits = useMemo(() => (index && !refused ? rankPaths(index, query).hits : []), [index, query, refused]);
  const current = Math.min(selected, Math.max(hits.length - 1, 0));

  useEffect(() => {
    listRef.current?.querySelector('[aria-selected="true"]')?.scrollIntoView?.({ block: "nearest" });
  }, [current, hits]);

  const pick = (path: string) => {
    onOpen({ kind: "file", root, path });
    onClose();
  };

  const move = (by: number) => {
    if (hits.length === 0) return;
    setSelected((current + by + hits.length) % hits.length);
  };

  const scope = !root ? "" : hostOf(root) !== "local" ? scopeLabel(root, servers) : label || baseName(root);

  return (
    <div className="fixed inset-0 z-50 flex justify-center bg-black/30 pt-[12vh]" onMouseDown={onClose}>
      <div
        role="dialog"
        aria-label={t("nav.quick_open.title")}
        className="h-fit w-[560px] max-w-[90vw] overflow-hidden rounded-lg border bg-popover text-popover-foreground shadow-lg"
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") {
            e.preventDefault();
            onClose();
          } else if (e.key === "ArrowDown") {
            e.preventDefault();
            move(1);
          } else if (e.key === "ArrowUp") {
            e.preventDefault();
            move(-1);
          } else if (e.key === "Enter" && hits[current]) {
            e.preventDefault();
            pick(hits[current].path);
          }
        }}
      >
        <input
          autoFocus
          value={query}
          onChange={(e) => {
            setQuery(e.target.value);
            setSelected(0);
          }}
          placeholder={t("nav.quick_open.placeholder")}
          role="combobox"
          aria-expanded="true"
          aria-controls="quick-open-list"
          className="w-full border-b bg-transparent px-3 py-2 text-sm outline-none"
        />
        {scope && <div className="truncate border-b px-3 py-1 text-xs text-muted-foreground">{t("nav.quick_open.scope", { name: scope })}</div>}
        <ul id="quick-open-list" role="listbox" ref={listRef} className="max-h-[50vh] overflow-auto py-1 text-sm">
          {!root ? (
            <li className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.no_scope")}</li>
          ) : refusal ? (
            <li role="status" className="px-3 py-2 text-muted-foreground">
              {refusalText(refusal)}
            </li>
          ) : (
            <>
              {!index ? (
                !failed && <li
 className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.loading")}</li>
              ) : hits.length === 0 ? (
                <li className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.empty")}</li>
              ) : (
                hits.map((h, i) => (
                  <li key={h.path} role="option" aria-selected={i === current}>
                    <button
                      type="button"
                      tabIndex={-1}
                      className={`w-full truncate px-3 py-1 text-left hover:bg-accent ${i === current ? "bg-accent text-accent-foreground" : ""}`}
                      onMouseMove={() => i !== current && setSelected(i)}
                      onClick={() => pick(h.path)}
                    >
                      {h.path}
                    </button>
                  </li>
                ))
              )}
            </>
          )}
        </ul>
        {index?.truncated && <div className="border-t px-3 py-1 text-xs text-muted-foreground">{t("nav.quick_open.truncated")}</div>}
      </div>
    </div>
  );
}
