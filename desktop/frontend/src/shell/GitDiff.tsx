import { copyOrSay } from "../clipboard";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { ThemedToken } from "shiki";
import { ChevronDown, ChevronUp, ChevronsDownUp, Copy, FileText, Minus, Plus, RefreshCw } from "lucide-react";
import { Git } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { GitLine } from "../models";
import { tokenLines } from "../gitHighlight";
import { langFor } from "../highlight";
import {
  DIFF_MODE_KEY,
  foldRuns,
  GIT_CHANGED_EVENT,
  GIT_STATUS_EVENT,
  lineKeys,
  statusMark,
  headerNotes,
  highlightPlan,
  nextStart,
  notifyGitChanged,
  pairRows,
  readDiffMode,
  statusColor,
  statusLetter,
  statusName,
  tidyDiff,
  type ScmDiff,
  type ScmHunk,
  type ScmStatus,
  type DiffMode,
  type Fold,
  type Row,
  gitErrorText,
  gitErrorToast,
} from "../scm";
import { t as say, useT } from "../i18n";
import { IconButton } from "./bits";
import { gitRefusal, refusalToast } from "../gitStatus";
import { toasts } from "../toasts";
import type { ServerInfo } from "../servers";
import { useWorktreeGuard } from "./WorktreeWriteGuard";
import { fileWatch } from "../fileWatch";

const CONTEXT = 10; // lines of context asked from git (hunk calls must repeat it)
const KEEP = 3; // unchanged lines kept beside a change when collapsed
const PAGE = 1500; // rows drawn before "show more"
const msg = gitErrorText;

type Tokens = { old: ThemedToken[][] | null; new: ThemedToken[][] | null; of: ScmDiff | null };
const NO_TOKENS: Tokens = { old: null, new: null, of: null };

async function highlight(diff: ScmDiff, path: string): Promise<Tokens> {
  const plan = highlightPlan(diff.hunks);
  const lang = langFor(path);
  const [o, n] = await Promise.all([tokenLines(plan.oldText, lang), tokenLines(plan.newText, lang)]);
  return { old: o, new: n, of: diff };
}
type Item = { li: number; line: GitLine };
type RowItem = { row: Row };

const isChangeLine = (l: GitLine) => l.kind !== "context";
const isChangeRow = (r: Row) => (!!r.left && r.left.kind !== "context") || (!!r.right && r.right.kind !== "context");

// The diff tab: one file's changes, unified or side by side, with stage /
// unstage for the file and for each hunk. A diff that cannot be read says so
// in the tab; a stage or unstage that fails or is refused is a toast.
export function GitDiffView({
  root,
  path,
  staged,
  servers = [],
  onOpenFile,
  onOpenDiff,
}: {
  root: string;
  /** Known servers: stage and unstage on an offline server's root are refused (FR-33). */
  servers?: readonly ServerInfo[];
  path: string;
  staged: boolean;
  onOpenFile: (path: string) => void;
  onOpenDiff: (path: string, staged: boolean) => void;
}) {
  const t = useT();
  const [diff, setDiff] = useState<ScmDiff | null>(null);
  const [error, setError] = useState("");
  const [acting, setActing] = useState(false);
  const [mode, setMode] = useState<DiffMode>(() => readDiffMode(window.localStorage));
  const [collapse, setCollapse] = useState(true);
  const [open, setOpen] = useState<Set<string>>(new Set()); // folds the person expanded
  const [limit, setLimit] = useState(PAGE);
  const [tokens, setTokens] = useState<Tokens>(NO_TOKENS);
  const seq = useRef(0);
  const scroller = useRef<HTMLDivElement>(null);
  const cursor = useRef(-1);
  const { guard: worktreeGuard, banner } = useWorktreeGuard(root);
  const offline = gitRefusal(root, { servers: [...servers] });
  const guard = (action: () => void) => {
    if (offline) toasts.push(refusalToast(offline));
    else worktreeGuard(action);
  };

  const shown = useRef<{ diff: ScmDiff; text: string } | null>(null);
  // A read over a diff on screen changes only what differs: the same answer
  // touches nothing, and a new one is coloured before it is drawn, so the
  // scroll and a selection stay. `quiet` is for the reads nobody asked for:
  // their failure leaves what is there.
  const load = useCallback(
    async (quiet = false) => {
      const n = ++seq.current;
      try {
        const d = tidyDiff(await Git.Diff(root, path, staged, CONTEXT));
        if (n !== seq.current) return;
        const text = JSON.stringify(d);
        if (shown.current?.text !== text) {
          if (shown.current && d.hunks.length) {
            const next = await highlight(d, path);
            if (n !== seq.current) return;
            setTokens(next);
          }
          shown.current = { diff: d, text };
          setDiff(d);
        }
        setError("");
      } catch (err) {
        if (n === seq.current && !(quiet && shown.current)) setError(msg(err));
      }
    },
    [root, path, staged],
  );

  useEffect(() => {
    shown.current = null;
    setDiff(null);
    setError("");
    setOpen(new Set());
    setLimit(PAGE);
    cursor.current = -1;
    void load();
    const on = () => void load();
    window.addEventListener("focus", on);
    window.addEventListener(GIT_CHANGED_EVENT, on);
    return () => {
      window.removeEventListener("focus", on);
      window.removeEventListener(GIT_CHANGED_EVENT, on);
    };
  }, [load]);

  // The file changing on disk (an agent, an editor) is told by the window's
  // file watcher: a status says "modified" before and after a second edit. The
  // index follows no file, so a staged diff goes by the status alone.
  useEffect(() => {
    if (!staged) return fileWatch.watchFile(root, path, () => "", () => void load(true));
  }, [root, path, staged, load]);
  useEffect(() => {
    let mark: string | null = null;
    const on = (e: Event) => {
      const { detail } = e as CustomEvent<{ root: string; status: ScmStatus }>;
      if (detail.root !== root) return;
      const next = statusMark(detail.status, path);
      if (mark !== null && mark !== next) void load(true);
      mark = next;
    };
    window.addEventListener(GIT_STATUS_EVENT, on);
    return () => window.removeEventListener(GIT_STATUS_EVENT, on);
  }, [root, path, load]);

  const plan = useMemo(() => highlightPlan(diff?.hunks ?? []), [diff]);
  // A first read draws plain text at once and colours it after.
  useEffect(() => {
    if (!diff?.hunks.length || tokens.of === diff) return;
    let live = true;
    void highlight(diff, path).then((next) => live && setTokens(next));
    return () => {
      live = false;
    };
  }, [diff, path, tokens.of]);
  const colours = tokens.of === diff ? tokens : NO_TOKENS;

  const pick = (m: DiffMode) => {
    setMode(m);
    try {
      window.localStorage.setItem(DIFF_MODE_KEY, m);
    } catch {
      // storage blocked: the choice lasts for this tab only
    }
  };

  const act = async (f: () => Promise<void>) => {
    setActing(true);
    try {
      await f();
      notifyGitChanged();
    } catch (err) {
      toasts.push(gitErrorToast(err));
      void load(); // "diff changed, refresh" and the like: show what is there now
    } finally {
      setActing(false);
    }
  };
  const stageFile = () => guard(() => void act(() => (staged ? Git.Unstage(root, [path]) : Git.Stage(root, [path]))));
  const hunkOp = (hi: number) => guard(() => void act(() => (staged ? Git.UnstageHunk(root, path, hi, diff!.diffHash, CONTEXT) : Git.StageHunk(root, path, hi, diff!.diffHash, CONTEXT))));
  const copy = () => void copyOrSay(path);

  const go = (dir: 1 | -1) => {
    const nodes = scroller.current?.querySelectorAll('[data-change="start"]');
    if (!nodes?.length) return;
    const i = nextStart(Array.from(nodes, (_, k) => k), cursor.current, dir);
    cursor.current = i;
    nodes[i].scrollIntoView({ block: "center" });
  };

  const hunkable = !!diff && !diff.tooLarge && !diff.truncated && !diff.binary && !["untracked", "renamed", "copied", ""].includes(diff.status);
  const other = !staged;
  const body = (() => {
    if (error) {
      return (
        <Notice>
          <p className="text-red-300">{error}</p>
          <button type="button" onClick={() => void load()} className="mt-2 rounded-md border border-line-strong px-2 py-1 text-xs hover:bg-white/8">
            {t("common.retry")}
          </button>
        </Notice>
      );
    }
    if (!diff) return <Notice>{t("scm.diff.loading")}</Notice>;
    if (diff.status === "")
      return (
        <Notice>
          {t("scm.diff.no_changes")}
          <button type="button" onClick={() => onOpenDiff(path, other)} className="mt-2 block text-xs text-accent-soft hover:underline">
            {other ? t("scm.diff.show_staged") : t("scm.diff.show_working")}
          </button>
        </Notice>
      );
    if (diff.tooLarge) return <Notice>{t("scm.diff.too_large")}</Notice>;
    const notes = headerNotes(diff.patchHeader);
    return (
      <>
        {(notes.length > 0 || diff.status === "untracked" || diff.truncated) && (
          <div className="shrink-0 space-y-0.5 border-b border-line bg-muted/30 px-3 py-1.5 font-mono text-2xs text-muted-fg">
            {diff.status === "untracked" && <div>{t("scm.diff.untracked_note")}</div>}
            {notes.map((n, i) => (
              <div key={i}>{n}</div>
            ))}
            {diff.truncated && <div className="text-amber-300">{t("scm.diff.truncated")}</div>}
          </div>
        )}
        {diff.binary ? (
          <Notice>{t("scm.diff.binary")}</Notice>
        ) : diff.hunks.length === 0 ? (
          <Notice>{notes.length ? notes.join(" · ") : t("scm.diff.no_changes")}</Notice>
        ) : mode === "unified" ? (
          <Unified diff={diff} plan={plan} tokens={colours} collapse={collapse} open={open} setOpen={setOpen} limit={limit} setLimit={setLimit} hunkable={hunkable} staged={staged} busy={acting} onHunk={hunkOp} scroller={scroller} />
        ) : (
          <Split diff={diff} plan={plan} tokens={colours} collapse={collapse} open={open} setOpen={setOpen} limit={limit} setLimit={setLimit} hunkable={hunkable} staged={staged} busy={acting} onHunk={hunkOp} scroller={scroller} />
        )}
      </>
    );
  })();

  const name = path.split("/").pop() ?? path;
  const canStage = !!diff && diff.status !== "";
  return (
    <div className="flex h-full min-h-0 flex-col bg-bg">
      {/* In a narrow pane the actions go to more lines: none is ever cut off. */}
      <div className="flex min-h-9 shrink-0 flex-wrap items-center gap-x-1 border-b border-line px-2 py-1">
        <div className="flex min-w-0 flex-1 basis-48 items-center gap-1">
          <span className={`w-4 text-center font-mono text-2xs ${diff ? statusColor(diff.status) : ""}`} title={diff?.status ? statusName(diff.status) : undefined}>
            {diff?.status ? statusLetter(diff.status) : ""}
          </span>
          <span className="min-w-0 truncate font-mono text-xs" title={path}>
            {diff?.origPath ? `${diff.origPath} → ${path}` : path}
          </span>
          <span className="shrink-0 rounded border border-line-strong px-1 text-3xs text-muted-fg">{staged ? t("scm.diff.staged") : t("scm.diff.working")}</span>
          {diff && (
            <span className="shrink-0 font-mono text-2xs">
              <span className="text-emerald-400">+{diff.added}</span> <span className="text-red-400">−{diff.deleted}</span>
            </span>
          )}
        </div>
        <div className="ml-auto flex flex-wrap items-center justify-end gap-1">
          <IconButton label={t("scm.diff.prev")} onClick={() => go(-1)}>
            <ChevronUp className="size-4" strokeWidth={1.75} />
          </IconButton>
          <IconButton label={t("scm.diff.next")} onClick={() => go(1)}>
            <ChevronDown className="size-4" strokeWidth={1.75} />
          </IconButton>
          <IconButton label={t("scm.diff.collapse")} active={collapse} onClick={() => setCollapse((c) => !c)}>
            <ChevronsDownUp className="size-4" strokeWidth={1.75} />
          </IconButton>
          <div role="group" aria-label={t("scm.diff.view")} className="mx-1 flex overflow-hidden rounded-md border border-line-strong text-2xs">
            {(["unified", "split"] as const).map((m) => (
              <button key={m} type="button" aria-pressed={mode === m} onClick={() => pick(m)} className={`px-2 py-1 ${mode === m ? "bg-white/12 text-fg" : "text-muted-fg hover:bg-white/8"}`}>
                {m === "unified" ? t("scm.diff.unified") : t("scm.diff.split")}
              </button>
            ))}
        </div>
        <button
          type="button"
          disabled={!canStage || acting}
          onClick={() => void stageFile()}
          className="flex items-center gap-1 rounded-md border border-line-strong px-2 py-1 text-2xs whitespace-nowrap hover:bg-white/8 disabled:opacity-40"
        >
          {staged ? <Minus className="size-3" /> : <Plus className="size-3" />}
          {staged ? t("scm.diff.unstage_file") : t("scm.diff.stage_file")}
        </button>
        <IconButton label={t("scm.open_file")} onClick={() => onOpenFile(path)}>
          <FileText className="size-4" strokeWidth={1.75} />
        </IconButton>
        <IconButton label={t("files.menu.copy_path")} onClick={copy}>
          <Copy className="size-4" strokeWidth={1.75} />
        </IconButton>
        <IconButton label={t("common.refresh")} onClick={() => void load()}>
          <RefreshCw className="size-4" strokeWidth={1.75} />
        </IconButton>
        </div>
      </div>
      {banner}
      <div className="sr-only" aria-live="polite">
        {diff ? t("scm.diff.live", { name, added: diff.added, deleted: diff.deleted }) : ""}
      </div>
      {body}
    </div>
  );
}

function Notice({ children }: { children: React.ReactNode }) {
  return <div className="flex flex-1 flex-col items-center justify-center px-6 text-center text-sm text-muted-fg">{children}</div>;
}

// ---- drawing ----

type ViewProps = {
  diff: ScmDiff;
  plan: ReturnType<typeof highlightPlan>;
  tokens: Tokens;
  collapse: boolean;
  open: Set<string>;
  setOpen: (s: Set<string>) => void;
  limit: number;
  setLimit: (n: number) => void;
  hunkable: boolean;
  staged: boolean;
  busy: boolean;
  onHunk: (hi: number) => void;
  scroller: React.RefObject<HTMLDivElement | null>;
};

// A line's text: shiki's tokens when they are ready, else the plain text.
function Text({ line, hi, li, plan, tokens }: { line: GitLine; hi: number; li: number; plan: ViewProps["plan"]; tokens: Tokens }) {
  const ref = plan.refs[hi]?.[li];
  const toks = ref ? tokens[ref.side === "old" ? "old" : "new"]?.[ref.i] : undefined;
  if (!toks) return <>{line.text.replace(/\r$/, "")}</>;
  return (
    <>
      {toks.map((tok, k) => (
        <span key={k} style={{ color: tok.color, fontStyle: tok.fontStyle && tok.fontStyle & 1 ? "italic" : undefined }}>
          {tok.content}
        </span>
      ))}
    </>
  );
}

const bg = (k: string) => (k === "add" ? "bg-emerald-500/10" : k === "del" ? "bg-red-500/10" : "");
const gutterBg = (k: string) => (k === "add" ? "bg-emerald-500/20 text-emerald-200/70" : k === "del" ? "bg-red-500/20 text-red-200/70" : "text-muted-fg/50");
const marker = (k: string) => (k === "add" ? "+" : k === "del" ? "−" : "");

function HunkBar({ hunk, hi, p }: { hunk: ScmHunk; hi: number; p: ViewProps }) {
  const t = useT();
  const label = p.staged ? t("scm.diff.unstage_hunk") : t("scm.diff.stage_hunk");
  return (
    <div className="sticky left-0 flex w-max items-center gap-3 px-2">
      <span className="text-sky-200/80">{hunk.header}</span>
      {p.hunkable && (
        <button type="button" disabled={p.busy} aria-label={`${label} ${hi + 1}`} onClick={() => p.onHunk(hi)} className="rounded border border-sky-300/30 px-1.5 text-2xs text-sky-100 hover:bg-sky-300/15 disabled:opacity-40">
          {label}
        </button>
      )}
    </div>
  );
}

function ShowMore({ p, left }: { p: ViewProps; left: number }) {
  const t = useT();
  return (
    <div className="sticky left-0 w-max px-3 py-2">
      <button type="button" onClick={() => p.setLimit(p.limit + PAGE)} className="rounded border border-line-strong px-2 py-1 text-2xs text-muted-fg hover:bg-white/8">
        {t("scm.diff.show_more", { count: left })}
      </button>
    </div>
  );
}

function FoldRow({ n, onOpen, cols }: { n: number; onOpen: () => void; cols?: number }) {
  const t = useT();
  const btn = (
    <button type="button" onClick={onOpen} className="sticky left-0 w-max px-3 py-0.5 text-2xs text-muted-fg/80 hover:text-fg">
      ⋯ {t("scm.diff.unchanged", { count: n })}
    </button>
  );
  return cols ? (
    <tr className="bg-muted/20">
      <td colSpan={cols}>{btn}</td>
    </tr>
  ) : (
    <div className="h-5 bg-muted/20">{btn}</div>
  );
}

function toggle(open: Set<string>, key: string, set: (s: Set<string>) => void) {
  const next = new Set(open);
  next.add(key);
  set(next);
}

function Unified(p: ViewProps) {
  let budget = p.limit;
  let total = 0;
  p.diff.hunks.forEach((h) => (total += h.lines.length));
  let prevChange = false;
  const keys = lineKeys(p.diff.hunks);
  const out: React.ReactNode[] = [];
  let cut = false;
  p.diff.hunks.forEach((h, hi) => {
    if (cut) return;
    out.push(
      <tr key={`h${hi}`} className="bg-sky-500/10">
        <td colSpan={4}>
          <HunkBar hunk={h} hi={hi} p={p} />
        </td>
      </tr>,
    );
    prevChange = false;
    const items: Item[] = h.lines.map((line, li) => ({ li, line }));
    const folded = p.collapse ? foldRuns(items, (i) => isChangeLine(i.line), KEEP) : items;
    folded.forEach((it) => {
      if (cut) return;
      if ("fold" in it) {
        const f = it as Fold<Item>;
        const key = keys.get(f.fold[0].line)!;
        if (p.open.has(key)) f.fold.forEach((x) => draw(x));
        else out.push(<FoldRow key={`f${key}`} cols={4} n={f.fold.length} onOpen={() => toggle(p.open, key, p.setOpen)} />);
        prevChange = false;
        return;
      }
      draw(it as Item);
    });
    function draw({ li, line }: Item) {
      if (budget <= 0) {
        cut = true;
        return;
      }
      budget--;
      const ch = isChangeLine(line);
      out.push(
        <tr key={keys.get(line)} className={bg(line.kind)} data-change={ch && !prevChange ? "start" : undefined}>
          <td className={`w-12 select-none px-2 text-right ${gutterBg(line.kind)}`}>{line.oldNo || ""}</td>
          <td className={`w-12 select-none px-2 text-right ${gutterBg(line.kind)}`}>{line.newNo || ""}</td>
          <td className={`w-5 select-none text-center ${line.kind === "add" ? "text-emerald-300" : "text-red-300"}`}>{marker(line.kind)}</td>
          <td className={`whitespace-pre pr-6 ${line.kind === "meta" ? "italic text-muted-fg/70" : ""}`}>
            <Text line={line} hi={hi} li={li} plan={p.plan} tokens={p.tokens} />
          </td>
        </tr>,
      );
      prevChange = ch;
    }
  });
  return (
    <div ref={p.scroller} className="min-h-0 flex-1 overflow-auto font-mono text-xs leading-5">
      <table role="table" aria-label={say("scm.diff.table", { path: p.diff.path })} className="w-max min-w-full border-collapse">
        <tbody>{out}</tbody>
      </table>
      {cut && <ShowMore p={p} left={Math.max(total - p.limit, 0)} />}
    </div>
  );
}

function Split(p: ViewProps) {
  const left = useRef<HTMLDivElement | null>(null);
  const right = useRef<HTMLDivElement | null>(null);
  const syncing = useRef(false);
  // The two panes scroll as one, both ways, so the lines stay side by side.
  const sync = (from: React.RefObject<HTMLDivElement | null>, to: React.RefObject<HTMLDivElement | null>) => () => {
    if (syncing.current || !from.current || !to.current) return;
    syncing.current = true;
    to.current.scrollTop = from.current.scrollTop;
    to.current.scrollLeft = from.current.scrollLeft;
    requestAnimationFrame(() => (syncing.current = false));
  };

  let budget = p.limit;
  let total = 0;
  let cut = false;
  const keys = lineKeys(p.diff.hunks);
  const rowKey = (r: Row) => `${r.left ? keys.get(r.left) : ""} | ${r.right ? keys.get(r.right) : ""}`;
  const lrows: React.ReactNode[] = [];
  const rrows: React.ReactNode[] = [];
  const side = (r: Row, which: "left" | "right", hi: number) => {
    const line = r[which];
    if (!line) return <div className="flex h-5 bg-muted/25" />;
    const li = p.diff.hunks[hi].lines.indexOf(line);
    const no = which === "left" ? line.oldNo : line.newNo;
    return (
      <div className={`flex h-5 ${bg(line.kind)}`}>
        <span className={`sticky left-0 z-[1] w-12 shrink-0 select-none bg-bg px-2 text-right ${gutterBg(line.kind)}`}>{no || ""}</span>
        <span className={`w-5 shrink-0 select-none text-center ${line.kind === "add" ? "text-emerald-300" : "text-red-300"}`}>{marker(line.kind)}</span>
        <span className={`whitespace-pre pr-6 ${line.kind === "meta" ? "italic text-muted-fg/70" : ""}`}>
          <Text line={line} hi={hi} li={li} plan={p.plan} tokens={p.tokens} />
        </span>
      </div>
    );
  };
  p.diff.hunks.forEach((h, hi) => {
    total += h.lines.length;
    if (cut) return;
    lrows.push(
      <div key={`h${hi}`} className="h-5 bg-sky-500/10">
        <HunkBar hunk={h} hi={hi} p={p} />
      </div>,
    );
    rrows.push(<div key={`h${hi}`} className="h-5 bg-sky-500/10" />);
    const rows: RowItem[] = pairRows(h.lines).map((row) => ({ row }));
    const folded = p.collapse ? foldRuns(rows, (r) => isChangeRow(r.row), KEEP) : rows;
    let prevChange = false;
    folded.forEach((it) => {
      if (cut) return;
      if ("fold" in it) {
        const f = it as Fold<RowItem>;
        const key = rowKey(f.fold[0].row);
        if (p.open.has(key)) f.fold.forEach((x) => draw(x));
        else {
          lrows.push(<FoldRow key={`f${key}`} n={f.fold.length} onOpen={() => toggle(p.open, key, p.setOpen)} />);
          rrows.push(<div key={`f${key}`} className="h-5 bg-muted/20" />);
        }
        prevChange = false;
        return;
      }
      draw(it as RowItem);
    });
    function draw({ row }: RowItem) {
      const key = rowKey(row);
      if (budget <= 0) {
        cut = true;
        return;
      }
      budget--;
      const ch = isChangeRow(row);
      lrows.push(
        <div key={key} data-change={ch && !prevChange ? "start" : undefined}>
          {side(row, "left", hi)}
        </div>,
      );
      rrows.push(<div key={key}>{side(row, "right", hi)}</div>);
      prevChange = ch;
    }
  });
  return (
    <div className="flex min-h-0 flex-1 flex-col font-mono text-xs leading-5">
      <div className="grid min-h-0 flex-1 grid-cols-2 divide-x divide-line-strong">
        <div ref={(el) => { left.current = el; p.scroller.current = el; }} role="region" aria-label={say("scm.diff.old_side")} onScroll={sync(left, right)} className="min-w-0 overflow-auto [scrollbar-width:none]">
          <div className="w-max min-w-full">{lrows}</div>
        </div>
        <div ref={right} role="region" aria-label={say("scm.diff.new_side")} onScroll={sync(right, left)} className="min-w-0 overflow-auto">
          <div className="w-max min-w-full">{rrows}</div>
        </div>
      </div>
      {cut && <ShowMore p={p} left={Math.max(total - p.limit, 0)} />}
    </div>
  );
}
