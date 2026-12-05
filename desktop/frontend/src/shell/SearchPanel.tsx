import { useEffect, useReducer, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Search } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { codedText, errorText } from "../coded";
import { useT } from "../i18n";
import { requestReveal } from "../reveal";
import { initialSearch, searchReducer, type SearchEventData } from "../search";
import { tabKey } from "../tabs";

// The Search tab of the right panel: a query box, Enter runs the search, and a
// flat list of results (file, line, snippet). The state rules live in
// src/search.ts. Nothing from Monaco is imported here (NFR-5).
export function SearchPanel({ root, focusSignal, onOpenFile }: { root: string; focusSignal: number; onOpenFile: (path: string) => void }) {
  const t = useT();
  const [state, dispatch] = useReducer(searchReducer, initialSearch);
  const [query, setQuery] = useState("");
  const [matchCase, setMatchCase] = useState(false);
  const [startError, setStartError] = useState("");
  const input = useRef<HTMLInputElement>(null);
  // The id the page is waiting on, to cancel it when a new search or the panel replaces it.
  const live = useRef("");

  useEffect(() => {
    const off = Events.On("search", (e: { data: SearchEventData }) => dispatch({ type: "event", event: e.data }));
    return () => {
      off();
      if (live.current) void Search.Cancel(live.current);
    };
  }, []);

  useEffect(() => {
    if (focusSignal > 0) {
      input.current?.focus();
      input.current?.select();
    }
  }, [focusSignal]);

  // A search belongs to the folder it ran in: another folder starts clean.
  useEffect(() => {
    if (live.current) void Search.Cancel(live.current);
    live.current = "";
    dispatch({ type: "clear" });
    setStartError("");
  }, [root]);

  const run = () => {
    if (!root || !query) return;
    if (live.current) void Search.Cancel(live.current);
    // The id is set before Start, so the first batch always has a known id.
    const id = crypto.randomUUID();
    live.current = id;
    setStartError("");
    dispatch({ type: "start", id, query, matchCase });
    Search.Start(id, root, query, matchCase).catch((err) => {
      if (live.current !== id) return;
      setStartError(errorText(err));
      dispatch({ type: "event", event: { id, files: null, done: true, truncated: "" } });
    });
  };

  const open = (path: string, m: { line: number; column: number; ranges: number[][] | null }) => {
    onOpenFile(path);
    const r = m.ranges?.[0];
    requestReveal(tabKey({ kind: "file", root, path }), { line: m.line, column: m.column, length: r ? r[1] - r[0] : undefined });
  };

  const error = startError || (state.error ? codedText(state.error.code, state.error.params, state.error.text) : "");

  return (
    <div className="flex h-full flex-col text-sm">
      <div className="flex shrink-0 items-center gap-1 border-b px-2 py-2">
        <input
          ref={input}
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => e.key === "Enter" && run()}
          placeholder={t("nav.search.placeholder")}
          aria-label={t("nav.search.tab")}
          className="min-w-0 flex-1 rounded border bg-transparent px-2 py-1 text-xs outline-none focus:border-accent"
        />
        <button
          type="button"
          title={t("nav.search.match_case")}
          aria-label={t("nav.search.match_case")}
          aria-pressed={matchCase}
          onClick={() => setMatchCase((v) => !v)}
          className={`shrink-0 rounded px-1.5 py-0.5 text-xs hover:bg-accent/20 ${matchCase ? "bg-accent/30 font-semibold" : "text-muted-fg"}`}
        >
          Aa
        </button>
      </div>
      <div className="flex-1 overflow-y-auto">
        {!root ? (
          <Note>{t("nav.search.no_scope")}</Note>
        ) : (
          <>
            {error && <div className="px-3 py-2 text-xs text-destructive">{error}</div>}
            {state.running && <Note>{t("nav.search.running")}</Note>}
            {!state.running && state.id && !error && state.total === 0 && <Note>{t("nav.search.empty")}</Note>}
            {state.groups.map((g) => (
              <div key={g.path} className="py-1">
                <div className="truncate px-3 text-xs font-semibold text-muted-fg" title={g.path}>
                  {g.path}
                </div>
                {g.matches.map((m) => (
                  <button
                    key={`${m.line}:${m.column}`}
                    type="button"
                    onClick={() => open(g.path, m)}
                    className="flex w-full gap-2 px-3 py-0.5 text-left text-xs hover:bg-accent/20"
                  >
                    <span className="w-8 shrink-0 text-right text-muted-fg">{m.line}</span>
                    <span className="truncate font-mono">{m.text}</span>
                  </button>
                ))}
              </div>
            ))}
            {state.truncated && <Note>{t(`nav.search.truncated.${state.truncated}` as never)}</Note>}
          </>
        )}
      </div>
      {state.total > 0 && <div className="shrink-0 border-t px-3 py-1 text-xs text-muted-fg">{t("nav.search.summary", { count: String(state.total), files: String(state.fileCount) })}</div>}
    </div>
  );
}

function Note({ children }: { children: React.ReactNode }) {
  return <div className="px-3 py-2 text-xs text-muted-fg">{children}</div>;
}
