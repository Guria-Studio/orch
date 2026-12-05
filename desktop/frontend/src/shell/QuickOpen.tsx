import { useEffect, useMemo, useState } from "react";
import { Search } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { errorText } from "../coded";
import { useT } from "../i18n";
import { buildIndex, cachedIndex, rankPaths, storeIndex, type PathIndex } from "../quickOpen";
import type { Tab } from "../tabs";
// ⌘P: a bare overlay over the scope's files. F2.4 finishes it (keyboard
// selection, focus restore, notices); the logic stays in src/quickOpen.ts.
export function QuickOpen({ root, onOpen, onClose }: { root: string; onOpen: (t: Tab) => void; onClose: () => void }) {
  const t = useT();
  const [query, setQuery] = useState("");
  const [index, setIndex] = useState<PathIndex | undefined>(() => (root ? cachedIndex(root) : undefined));
  const [error, setError] = useState("");

  useEffect(() => {
    if (!root) return;
    let live = true;
    Search.Paths(root).then(
      (list) => {
        const ix = buildIndex(root, list);
        storeIndex(ix);
        if (live) setIndex(ix);
      },
      (err) => live && setError(errorText(err)),
    );
    return () => {
      live = false;
    };
  }, [root]);

  const hits = useMemo(() => (index ? rankPaths(index, query).hits : []), [index, query]);
  const pick = (path: string) => {
    onOpen({ kind: "file", root, path });
    onClose();
  };

  return (
    <div className="fixed inset-0 z-50 flex justify-center bg-black/30 pt-[12vh]" onMouseDown={onClose}>
      <div
        role="dialog"
        aria-label={t("nav.quick_open.title")}
        className="h-fit w-[560px] max-w-[90vw] overflow-hidden rounded-lg border bg-popover text-popover-foreground shadow-lg"
        onMouseDown={(e) => e.stopPropagation()}
        onKeyDown={(e) => {
          if (e.key === "Escape") onClose();
          else if (e.key === "Enter" && hits[0]) pick(hits[0].path);
        }}
      >
        <input
          autoFocus
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t("nav.quick_open.placeholder")}
          className="w-full border-b bg-transparent px-3 py-2 text-sm outline-none"
        />
        <ul className="max-h-[50vh] overflow-auto py-1 text-sm">
          {!root ? (
            <li className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.no_scope")}</li>
          ) : error ? (
            <li className="px-3 py-2 text-destructive">{error}</li>
          ) : !index ? (
            <li className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.loading")}</li>
          ) : hits.length === 0 ? (
            <li className="px-3 py-2 text-muted-foreground">{t("nav.quick_open.empty")}</li>
          ) : (
            hits.map((h) => (
              <li key={h.path}>
                <button type="button" className="w-full truncate px-3 py-1 text-left hover:bg-accent" onClick={() => pick(h.path)}>
                  {h.path}
                </button>
              </li>
            ))
          )}
        </ul>
      </div>
    </div>
  );
}
