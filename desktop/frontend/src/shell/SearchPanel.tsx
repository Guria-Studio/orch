import { useEffect, useReducer, useRef, useState } from "react";
import { Events } from "@wailsio/runtime";
import { Search } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { causeOf } from "../coded";
import { codedToast, toasts } from "../toasts";
import { refusalText, scopeRefusal } from "../gitStatus";
import { hostOf, scopeLabel as remoteScopeLabel, placeText } from "../hosts";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { requestReveal } from "../reveal";
import { highlightSegments, initialSearch, searchNotice, searchReducer, selectedMatch, shouldRun, summaryVars, type SearchEventData, type SearchMatchData } from "../search";
import { tabKey } from "../tabs";

const DEBOUNCE_MS = 250;

// The Search tab of the right panel: a scope label, a query box (debounced,
// Enter runs at once), a match-case toggle, and the results grouped by file
// with the matched text marked. ↑/↓ walk the rows, Enter opens the selected
// one, Esc cancels. The state rules live in src/search.ts. Nothing from Monaco
// is imported here (NFR-5).
export function SearchPanel({
  root,
  scopeLabel,
  servers = [],
  focusSignal,
  onOpenFile,
}: {
  root: string;
  /** Known servers, to name a remote scope `devbox: /srv/app`. */
  servers?: readonly ServerInfo[];
  /** The folder's name (worktreeLabel for a task worktree). */
  scopeLabel?: string;
  focusSignal: number;
  onOpenFile: (path: string) => void;
}) {
  const t = useT();
  const [state, dispatch] = useReducer(searchReducer, initialSearch);
  const [query, setQuery] = useState("");
  const [matchCase, setMatchCase] = useState(false);
  const input = useRef<HTMLInputElement>(null);
  // The id the page is waiting on, to cancel it when a new search or the panel replaces it.
  const live = useRef("");
  const timer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  // An offline server's scope shows the message and sends nothing (FR-33).
  const refusal = root ? scopeRefusal("search", root, { servers: [...servers] }) : null;
  const refusalRef = useRef(refusal);
  refusalRef.current = refusal;

  const cancel = () => {
    clearTimeout(timer.current);
    if (live.current) void Search.Cancel(live.current);
    live.current = "";
    dispatch({ type: "cancel" });
  };

  const run = (q: string, mc: boolean) => {
    clearTimeout(timer.current);
    if (!root || !shouldRun(q) || refusalRef.current) return;
    if (live.current) void Search.Cancel(live.current);
    // The id is set before Start, so the first batch always has a known id.
    const id = crypto.randomUUID();
    live.current = id;
    dispatch({ type: "start", id, query: q, matchCase: mc });
    Search.Start(id, root, q, mc).catch((err) => {
      if (live.current !== id) return;
      const c = causeOf(err);
      dispatch({
        type: "event",
        event: { id, files: null, done: true, truncated: "", error: String((err as Error | null)?.message ?? err), errorCode: c?.code, params: c?.params },
      });
    });
  };
  const runRef = useRef(run);
  runRef.current = run;

  useEffect(() => {
    const off = Events.On("search", (e: { data: SearchEventData }) => dispatch({ type: "event", event: e.data }));
    return () => {
      off();
      clearTimeout(timer.current);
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
    clearTimeout(timer.current);
    if (live.current) void Search.Cancel(live.current);
    live.current = "";
    dispatch({ type: "clear" });
  }, [root]);

  const onQuery = (value: string) => {
    setQuery(value);
    // A new query cancels the one in flight; the next runs after the pause.
    clearTimeout(timer.current);
    if (live.current) {
      void Search.Cancel(live.current);
      live.current = "";
      dispatch({ type: "cancel" });
    }
    if (!shouldRun(value)) {
      dispatch({ type: "clear" });
      return;
    }
    timer.current = setTimeout(() => runRef.current(value, matchCase), DEBOUNCE_MS);
  };

  const open = (path: string, m: Pick<SearchMatchData, "line" | "column" | "ranges">) => {
    onOpenFile(path);
    const r = m.ranges?.[0];
    requestReveal(tabKey({ kind: "file", root, path }), { line: m.line, column: m.column, length: r ? r[1] - r[0] : undefined });
  };

  const onKeyDown = (e: React.KeyboardEvent) => {
    if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      dispatch({ type: "move", delta: e.key === "ArrowDown" ? 1 : -1 });
    } else if (e.key === "Enter") {
      const sel = selectedMatch(state);
      // With a row selected on this query's results, Enter opens it; else it runs now.
      if (sel && state.query === query && state.matchCase === matchCase) open(sel.path, sel.match);
      else run(query, matchCase);
    } else if (e.key === "Escape") {
      cancel();
    }
  };

  const toggleCase = () => {
    const next = !matchCase;
    setMatchCase(next);
    run(query, next);
  };

  // Keep the selected row in view as the arrows move it.
  const selectedRow = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    selectedRow.current?.scrollIntoView?.({ block: "nearest" });
  }, [state.selected]);

  const notice = searchNotice(state);
  // A search that failed says so in a toast, once per search.
  const told = useRef("");
  useEffect(() => {
    if (notice?.kind !== "error" || told.current === state.id) return;
    told.current = state.id;
    toasts.push(codedToast("error", notice.code, notice.params, notice.text));
  }, [notice, state.id]);
  const sel = selectedMatch(state);
  const v = summaryVars(state);

  return (
    <div className="flex h-full flex-col text-sm">
      {root && (
        <div className="shrink-0 truncate px-3 pt-2 text-xs font-semibold text-muted-fg/80" title={placeText(root)}>
          {(hostOf(root) !== "local" ? remoteScopeLabel(root, servers) : scopeLabel) || root.split("/").filter(Boolean).pop() || root}
        </div>
      )}
      <div className="flex shrink-0 items-center gap-1 border-b border-line px-2 py-2">
        <input
          ref={input}
          value={query}
          onChange={(e) => onQuery(e.target.value)}
          onKeyDown={onKeyDown}
          placeholder={t("nav.search.placeholder")}
          aria-label={t("nav.search.tab")}
          className="min-w-0 flex-1 rounded border bg-transparent px-2 py-1 text-xs outline-none focus:border-accent"
        />
        <button
          type="button"
          title={t("nav.search.match_case")}
          aria-label={t("nav.search.match_case")}
          aria-pressed={matchCase}
          onClick={toggleCase}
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
            {refusal && (
              <div role="status" className="px-3 py-2 text-xs text-amber-300">
                {refusalText(refusal)}
              </div>
            )}
            {state.running && <Note>{t("nav.search.running")}</Note>}
            {state.groups.map((g) => (
              <div key={g.path} className="py-1">
                <div className="flex gap-2 px-3 text-xs font-semibold text-muted-fg" title={g.path}>
                  <span className="min-w-0 flex-1 truncate">{g.path}</span>
                  <span className="shrink-0 font-normal">{g.matches.length}</span>
                </div>
                {g.matches.map((m) => {
                  const on = sel?.path === g.path && sel.match === m;
                  return (
                    <button
                      key={`${m.line}:${m.column}`}
                      ref={on ? selectedRow : undefined}
                      type="button"
                      aria-current={on || undefined}
                      onClick={() => open(g.path, m)}
                      className={`flex w-full gap-2 px-3 py-0.5 text-left text-xs hover:bg-accent/20 ${on ? "bg-accent/30" : ""}`}
                    >
                      <span className="w-8 shrink-0 text-right text-muted-fg">{m.line}</span>
                      <span className="truncate font-mono">
                        {highlightSegments(m.text, m.ranges).map((seg, i) =>
                          seg.marked ? (
                            <mark key={i} className="rounded-sm bg-accent/40 text-inherit">
                              {seg.text}
                            </mark>
                          ) : (
                            <span key={i}>{seg.text}</span>
                          ),
                        )}
                      </span>
                    </button>
                  );
                })}
              </div>
            ))}
            {(notice?.kind === "truncated" || notice?.kind === "empty") && <Note>{t(notice.key as never)}</Note>}
          </>
        )}
      </div>
      {state.total > 0 && <div className="shrink-0 border-t border-line px-3 py-1 text-xs text-muted-fg">{t("nav.search.summary", v)}</div>}
    </div>
  );
}

function Note({ children }: { children: React.ReactNode }) {
  return <div className="px-3 py-2 text-xs text-muted-fg">{children}</div>;
}
