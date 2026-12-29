import { Fragment, useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { flushSync } from "react-dom";
import { Events } from "@wailsio/runtime";
import { copyOrSay } from "../clipboard";
import { ArrowDown, ArrowUp, Brain, Check, ChevronDown, ChevronRight, Copy, FolderOpen, GitBranch, LoaderCircle, Monitor, Square, X } from "lucide-react";
import { ChatService, Files } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Workspace } from "../api";
import type { Conversation, Item } from "../chat";
import { added, clock, composerPlaceholder, groupRuns, isNearBottom, permissionLabel, running, sendBlockedReason, shouldEscStop, splitPath, turnStatus, turns, type FileChange } from "../chatView";
import { Markdown } from "./Code";
import { ChatCodeBlock } from "./CodeActions";
import { ToolRun } from "./ToolRun";
import { Diff, PlanList, ToolRow } from "./ToolRow";
import { AgentLogo, AgentPicker, useConnectedAgents } from "./AgentPicker";
import { brandFor } from "../agentBrand";
import { splitSpec } from "../agentPicker";
import { fromCode, useT } from "../i18n";
import { toast, toastError } from "../toasts";
import {
  insertCommand,
  draftExtra,
  imageProblem,
  insertMention,
  leads,
  MAX_IMAGES,
  mentionAt,
  PATH_DRAG_TYPE,
  pruneMentions,
  rankCommands,
  readPathDrag,
  relInRoot,
  slashAt,
  strayCommand,
  unsent,
  splitDataURL,
  type Cmd,
  type SendExtra,
} from "../composer";
import { loadHistory, remember, saveHistory, step, wantsHistory, type HistoryEntry, type Nav } from "../promptHistory";
import type { Img, QueueAction, QueueState } from "../promptQueue";
import { commandRows, ComposerMenu, ImageStrip, MentionBackdrop, pathRows, QueuePanel, useMentionSearch } from "./composerUI";
import { AttachButton, ContextRing, ModelPill, ModeShield } from "./composerControls";
import { checkoutKind, type CheckoutInfo } from "../sessionOptions";
import { canSend, pendingPermission } from "../chat";
import type { ServerInfo, ServersState } from "../servers";
import { hostLabel, parseRoot, placeText } from "../hosts";
import { canAct } from "../servers";
import { ShowItem } from "./show/ShowItem";
import { ShowActionsContext, type ShowActions } from "./show/actions";

// The server a remote conversation's composer must not send to right now, or
// null (local folder, or its server is connected).
function offlineSend(root: string, servers: ServersState): { server: string } | null {
  const g = canSend({ root }, servers);
  return g.ok ? null : { server: g.params.server };
}


// A conversation with an agent, after T3 Code: the thread, then the composer.
export function Thread({
  conversation,
  onSend,
  onCancel,
  onOpenFile,
  onQueue,
  onCode,
  project = "",
  servers,
  onOpenTask,
  onRunRequest,
  noSend,
}: {
  conversation: Conversation;
  onSend: (text: string, extra?: SendExtra) => Promise<void>;
  onCancel: () => void;
  onOpenFile: (path: string) => void;
  onQueue?: (a: QueueAction) => void; // follow-ups typed while a turn runs
  onCode?: (text: string, run: boolean) => void; // a shell code block's Send to terminal (run false) / Run, to the project's terminal
  project?: string; // projectBase of the conversation's project, what a task row opens ("" when orch does not know it)
  servers?: ServersState; // a component's actions wait while the conversation's server is offline
  onOpenTask?: (project: string, task: string) => void; // a task row of an orch_show component
  onRunRequest?: (root: string) => void; // an Estimate's Run (F10)
  noSend?: boolean; // no message can go now; the banner above says why
}) {
  const t = useT();
  // A component's Adjust puts a draft in the composer, focused, not sent.
  const [draft, setDraft] = useState<{ id: string; text: string }>();
  if (draft && draft.id !== conversation.id) setDraft(undefined);
  const can = servers ? canAct(conversation.root, servers) : ({ ok: true } as const);
  const blocked = can.ok ? "" : fromCode(can.code, can.code, can.params);
  const actions = useMemo<ShowActions>(
    () => ({
      conversationId: conversation.id,
      project,
      root: conversation.root,
      blocked,
      openTask: (p, task) => onOpenTask?.(p, task),
      runRequest: (root) => onRunRequest?.(root),
      draft: (text) => setDraft({ id: conversation.id, text }),
    }),
    [conversation.id, conversation.root, project, blocked, onOpenTask, onRunRequest],
  );
  const scroller = useRef<HTMLDivElement>(null);
  const content = useRef<HTMLDivElement>(null);
  // Following the end of the thread, until the person scrolls up. The ref is
  // what the layout code reads; the state only decides the "Jump" button.
  const pinnedRef = useRef(true);
  const [pinned, setPinned] = useState(true);
  const [fresh, setFresh] = useState(false);
  const toBottom = () => {
    const el = scroller.current;
    if (el) el.scrollTop = el.scrollHeight;
  };
  const repin = () => {
    pinnedRef.current = true;
    setPinned(true);
    setFresh(false);
    toBottom();
  };
  const onScroll = () => {
    const el = scroller.current;
    if (!el) return;
    const near = isNearBottom(el.scrollTop, el.clientHeight, el.scrollHeight);
    pinnedRef.current = near;
    setPinned(near);
    if (near) setFresh(false);
  };
  // A message opened or folded by hand: stop following the end, so its growth
  // does not pull the view there, then see where that leaves it.
  const hold = (change: () => void) => {
    pinnedRef.current = false;
    change();
    onScroll();
  };
  useLayoutEffect(repin, [conversation.id]);
  useLayoutEffect(() => {
    if (pinnedRef.current) toBottom();
    else setFresh(true);
  }, [conversation.items]);
  // Content that grows without new items (a diff opening, an image loading)
  // keeps a pinned view at the end too.
  useEffect(() => {
    const el = content.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(() => pinnedRef.current && toBottom());
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // What shows after a turn's last item: how it went, then the files it changed
  // (those once it ends). The turn still running shows its status at the end.
  const items = conversation.items;
  const after = useMemo(() => {
    const m = new Map<number, { user?: Extract<Item, { kind: "user" }>; changes?: FileChange[]; running: boolean }>();
    turns(items).forEach((turn, i, all) => {
      const isRunning = conversation.busy && i === all.length - 1;
      const first = items[turn.start];
      m.set(turn.end, { user: first?.kind === "user" ? first : undefined, changes: turn.changes.length && !isRunning ? turn.changes : undefined, running: isRunning });
    });
    return m;
  }, [items, conversation.busy]);
  const segments = useMemo(() => groupRuns(items), [items]);
  const lastTurn = conversation.busy ? after.get(items.length - 1) : undefined;

  const tail = (index: number) => {
    const a = after.get(index);
    if (!a) return null;
    return (
      <>
        <StatusLine user={a.user ?? {}} running={a.running} />
        {a.changes && <Changes changes={a.changes} root={conversation.root} onOpenFile={onOpenFile} />}
      </>
    );
  };

  return (
    <div className="flex h-full flex-col">
      <div className="relative min-h-0 flex-1">
        <div ref={scroller} onScroll={onScroll} data-thread-scroller className="h-full overflow-y-auto">
          <ShowActionsContext.Provider value={actions}>
          <div ref={content} className="mx-auto flex max-w-3xl flex-col gap-4 px-6 py-6 select-text">
            {segments.map((seg) =>
              seg.type === "item" ? (
                <Fragment key={seg.index}>
                  <ItemView item={items[seg.index]} conversation={conversation} onOpenFile={onOpenFile} onCode={onCode} hold={hold} />
                  {tail(seg.index)}
                </Fragment>
              ) : (
                <Fragment key={seg.indexes[0]}>
                  <ToolRun items={seg.indexes.map((i) => items[i])} busy={conversation.busy && seg.indexes[seg.indexes.length - 1] === items.length - 1}>
                    {seg.indexes.map((i) => (
                      <ItemView key={i} item={items[i]} conversation={conversation} onOpenFile={onOpenFile} onCode={onCode} hold={hold} />
                    ))}
                  </ToolRun>
                  {tail(seg.indexes[seg.indexes.length - 1])}
                </Fragment>
              ),
            )}
            {conversation.busy && !lastTurn && <StatusLine user={{}} running />}
          </div>
          </ShowActionsContext.Provider>
        </div>
        {!pinned && (
          <button
            type="button"
            onClick={repin}
            className="absolute bottom-3 left-1/2 flex -translate-x-1/2 items-center gap-1.5 rounded-full border border-line-strong bg-card px-3 py-1 text-xs text-fg shadow-lg shadow-black/30 hover:bg-muted"
          >
            <ArrowDown className="size-3.5" />
            {t("chat.thread.jump")}
            {fresh && <span className="rounded-full bg-accent px-1.5 text-2xs text-white">{t("chat.thread.new")}</span>}
          </button>
        )}
      </div>
      <Composer
        key={conversation.id}
        conversation={conversation}
        busy={conversation.busy}
        root={conversation.root}
        commands={conversation.commands ?? null}
        imagesAllowed={!!conversation.capabilities?.image}
        imagesReason={t("chat.images.unsupported")}
        initialText={draft?.id === conversation.id ? draft.text : undefined}
        disabled={noSend}
        queue={conversation.queue}
        onQueue={onQueue}
        onSend={async (text, extra) => {
          repin();
          await onSend(text, extra);
        }}
        onCancel={onCancel}
      />
    </div>
  );
}

// A second counter for the running turn only: its one timer exists while the
// turn runs and is cleared when it ends or the line unmounts.
function useNow(active: boolean) {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (!active) return;
    setNow(Date.now());
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [active]);
  return now;
}

// "Working for 12s" under the running turn; "Worked for 12s", "Interrupted
// after 12s" or "Failed after 12s" once it is over.
function StatusLine({ user, running }: { user: { at?: number; end?: { at: number; reason: string } }; running: boolean }) {
  useT();
  const now = useNow(running);
  const st = turnStatus(user, running, now);
  if (!st) return null;
  const icon =
    st.state === "running" ? <LoaderCircle className="size-3.5 animate-spin" /> : st.state === "ok" ? <Check className="size-3.5" /> : st.state === "error" ? <X className="size-3.5 text-red-400" /> : <Square className="size-3 fill-current" />;
  return (
    <div className={`flex items-center gap-2 text-xs tabular-nums ${st.state === "error" ? "text-red-300" : "text-muted-fg"}`}>
      {icon}
      {st.text}
    </div>
  );
}

function ItemView({ item, conversation, onOpenFile, onCode, hold }: { item: Item; conversation: Conversation; onOpenFile: (path: string) => void; onCode?: (text: string, run: boolean) => void; hold: (change: () => void) => void }) {
  const t = useT();
  switch (item.kind) {
    case "user":
      return (
        <div className="group ml-auto flex max-w-[85%] flex-col items-end gap-1">
          {item.images && item.images.length > 0 && (
            <div className="flex flex-wrap justify-end gap-1.5">
              {item.images.map((src, i) => (
                <img key={i} src={src} alt="" className="max-h-32 max-w-48 rounded-lg border border-line object-cover" />
              ))}
            </div>
          )}
          {!!item.imagesLeftOut && <div className="text-xs text-muted-fg">{t("chat.thread.images_left_out", { count: item.imagesLeftOut })}</div>}
          {item.text && <UserText key={conversation.id} text={item.text} hold={hold} />}
          <Actions text={item.text} at={item.at} />
        </div>
      );
    case "agent":
      return (
        <div className="group flex flex-col gap-1.5">
          <Markdown text={item.text} onOpenFile={onOpenFile} codeBlock={(code, lang) => <ChatCodeBlock code={code} lang={lang} onTerminal={onCode} />} />
          <Actions text={item.text} at={item.at} />
        </div>
      );
    case "thought":
      return (
        <details className="group text-xs text-muted-fg">
          <summary className="flex cursor-pointer list-none items-center gap-1.5 hover:text-fg">
            <Brain className="size-3.5" /> {t("chat.thread.thinking")}
            <ChevronRight className="size-3 transition-transform group-open:rotate-90" />
          </summary>
          <div className="mt-1.5 border-l border-line pl-3 break-words whitespace-pre-wrap">{item.text}</div>
        </details>
      );
    case "tool":
      return item.hidden ? null : <ToolRow item={item} />;
    case "permission":
      return <PermissionCard item={item} conversation={conversation} />;
    case "show":
      return <ShowItem item={item} />;
    case "plan":
      return <PlanList entries={item.entries} />;
    case "note":
      return <div className="text-xs break-words text-muted-fg">{placeText(item.text)}</div>;
    case "error":
      return <div className="rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs break-words text-red-300">{placeText(item.text)}</div>;
  }
}

// The person's own text. Taller than 14 lines as drawn at this width, it shows
// 10 and a button for the rest (the gap: never fold to hide a line or two). The
// whole text stays in the page, so a screen reader and a selection get all of it.
function UserText({ text, hold }: { text: string; hold: (change: () => void) => void }) {
  const t = useT();
  const id = useId();
  const bubble = useRef<HTMLDivElement>(null);
  const body = useRef<HTMLDivElement>(null);
  const [tall, setTall] = useState(false);
  const [open, setOpen] = useState(false);
  // Before the first paint, so a long one never shows whole and then folds;
  // again when its width or height changes (the window, the panels).
  useLayoutEffect(() => {
    const el = body.current!;
    const measure = () => setTall(el.offsetHeight > 14 * (parseFloat(getComputedStyle(el).lineHeight) || 20));
    measure();
    if (typeof ResizeObserver === "undefined") return;
    const ro = new ResizeObserver(measure);
    ro.observe(el);
    return () => ro.disconnect();
  }, [text]);
  // Opened, the message stays where it was; folded again, its start is in view.
  const toggle = () =>
    hold(() => {
      const el = bubble.current!;
      const scroller = el.closest("[data-thread-scroller]")!;
      const top = () => el.getBoundingClientRect().top - scroller.getBoundingClientRect().top;
      const before = top();
      flushSync(() => setOpen(!open));
      scroller.scrollTop += top() - (open ? Math.max(before, 8) : before);
    });
  return (
    <div ref={bubble} className="max-w-full rounded-2xl rounded-br-md bg-muted px-4 py-2.5 text-sm">
      {/* clip, not hidden: dragging a selection must not scroll the fold */}
      <div id={id} className={tall && !open ? "max-h-50 overflow-clip [mask-image:linear-gradient(to_bottom,black_70%,transparent)]" : undefined}>
        <div ref={body} className="break-words whitespace-pre-wrap">
          {text}
        </div>
      </div>
      {tall && (
        <button
          type="button"
          aria-expanded={open}
          aria-controls={id}
          onClick={toggle}
          className="mt-1.5 rounded text-xs font-medium text-muted-fg select-none hover:text-fg focus-visible:ring-1 focus-visible:ring-accent focus-visible:outline-none"
        >
          {t(open ? "chat.thread.show_less" : "chat.thread.show_all")}
        </button>
      )}
    </div>
  );
}

// What can be done with a message: copy it, and when it was written. (Forking
// the conversation from a message is not here: the agent protocol has no way
// to branch a session.)
function Actions({ text, at }: { text: string; at?: number }) {
  const t = useT();
  const [copied, setCopied] = useState(false);
  return (
    <div className="flex items-center gap-2 text-2xs text-muted-fg/70 opacity-0 transition-opacity group-hover:opacity-100 focus-within:opacity-100">
      <button
        type="button"
        aria-label={t("common.copy")}
        title={t("common.copy")}
        onClick={() => void copyOrSay(text).then((ok) => ok && (setCopied(true), setTimeout(() => setCopied(false), 1500)))}
        className="hover:text-fg"
      >
        {copied ? <Check className="size-3.5 text-emerald-500" /> : <Copy className="size-3.5" />}
      </button>
      {at !== undefined && <span className="tabular-nums">{clock(at)}</span>}
    </div>
  );
}

// The files the agent changed in a turn, as its edit and write tool calls
// reported them, each expandable to its diff.
function Changes({ changes, root, onOpenFile }: { changes: FileChange[]; root: string; onOpenFile: (path: string) => void }) {
  const t = useT();
  return (
    <div className="rounded-lg border border-line bg-card/60 p-3 text-[13px]">
      <div className="mb-1.5 flex items-baseline gap-2 text-muted-fg">
        <span>{t("chat.thread.files_changed", { count: changes.length })}</span>
        <span className="font-mono text-2xs text-emerald-500">+{added(changes)}</span>
      </div>
      {changes.map((f) => {
        const { name, dir } = splitPath(f.path, root);
        return (
          <details key={f.path} className="group/f">
            <summary className="flex cursor-pointer list-none items-center gap-2 rounded py-1 hover:bg-muted/50">
              <ChevronRight className="size-3.5 shrink-0 text-muted-fg transition-transform group-open/f:rotate-90" />
              <button
                type="button"
                title={t("chat.thread.open_file", { path: f.path })}
                onClick={(e) => (e.preventDefault(), onOpenFile(f.path))}
                className="min-w-0 truncate font-medium hover:underline"
              >
                {name}
              </button>
              <span className="ml-auto min-w-0 shrink-[999] truncate font-mono text-2xs text-muted-fg" dir="rtl">
                <bdi>{dir}</bdi>
              </span>
              <span className="shrink-0 font-mono text-2xs text-emerald-500">+{f.added}</span>
              {f.removed > 0 && <span className="shrink-0 font-mono text-2xs text-red-400">-{f.removed}</span>}
            </summary>
            <div className="space-y-2 pb-1 pl-5">
              {f.diffs.map((d, i) => (
                <Diff key={i} path={f.path} oldText={d.oldText} newText={d.newText} />
              ))}
            </div>
          </details>
        );
      })}
    </div>
  );
}

function PermissionCard({ item, conversation }: { item: Extract<Item, { kind: "permission" }>; conversation: Conversation }) {
  const t = useT();
  // A request still open on a server's chat is the one the replay brought back.
  const host = parseRoot(conversation.root).host;
  const replayedOn = host !== "local" && pendingPermission(conversation) === item ? host : "";
  const style = (kind: string) =>
    kind.startsWith("allow") ? "border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/10" : "border-red-500/40 text-red-300 hover:bg-red-500/10";
  return (
    <div className={`rounded-lg border p-3 ${item.done ? "border-line" : "border-accent/50 bg-accent/5"}`}>
      <div className="mb-2 text-[13px] font-medium break-words">{item.title}</div>
      {replayedOn && <div className="mb-2 text-2xs text-muted-fg">{t("remote.chat.permission_replayed", { server: replayedOn })}</div>}
      <div className="flex flex-wrap gap-2">
        {item.options.map((o) => (
          <button
            key={o.optionId}
            type="button"
            disabled={item.done}
            title={o.kind === "allow_always" ? t("chat.permission.always_hint") : undefined}
            onClick={() => ChatService.Answer(conversation.id, item.id, o.optionId).catch((e) => toastError(e))}
            className={`max-w-full rounded-md border px-3 py-1 text-xs font-medium break-words disabled:cursor-default disabled:opacity-60 ${style(o.kind)} ${item.choice === o.optionId ? "ring-1 ring-current" : ""}`}
          >
            {permissionLabel(o)}
          </button>
        ))}
        {item.done && !item.choice && <span className="self-center text-2xs text-muted-fg">{t("chat.permission.cancelled")}</span>}
      </div>
    </div>
  );
}

const readDataURL = (f: Blob) =>
  new Promise<string>((resolve, reject) => {
    const r = new FileReader();
    r.onload = () => resolve(String(r.result));
    r.onerror = () => reject(r.error);
    r.readAsDataURL(f);
  });

// What Wails sends for a Finder drop: the paths and the drop target's attributes.
type FinderDrop = { files?: string[]; details?: { attributes?: Record<string, string> } | null };

const boxPad = "px-4 pt-3 pb-1 text-sm";

// The composer: Enter sends, Shift+Enter is a new line; Stop while a turn
// runs, and Enter then queues the message when the thread has a queue. "/"
// lists the agent's commands (only one that starts the message runs); "@" finds a file or folder to mention
// (or drag one from the file tree); images paste or drop in when the agent
// takes them; ↑/↓ recall the prompts sent in this folder.
export function Composer({
  conversation,
  busy,
  onSend,
  onCancel,
  header,
  disabled: disabledProp,
  disabledReason: reasonProp,
  noAgent,
  initialText,
  root,
  commands,
  imagesAllowed,
  imagesReason,
  queue,
  onQueue,
  servers,
}: {
  conversation?: Conversation;
  busy: boolean;
  onSend: (text: string, extra?: SendExtra) => Promise<void>;
  onCancel?: () => void;
  header?: React.ReactNode;
  disabled?: boolean;
  disabledReason?: string; // why `disabled`, shown on the Send button
  noAgent?: boolean;
  initialText?: string; // put in the box (a first prompt that did not go)
  root?: string; // the folder: what @ finds, whose prompts ↑ recalls
  commands?: Cmd[] | null; // the agent's slash commands; null: not received yet; undefined: no "/" menu
  imagesAllowed?: boolean; // the agent takes images
  imagesReason?: string; // why not, when it does not
  queue?: QueueState;
  onQueue?: (a: QueueAction) => void;
  servers?: ServersState; // a remote folder's server offline: the box can be read, not sent (FR-47)
}) {
  const t = useT();
  const offline = servers ? offlineSend(conversation?.root ?? root ?? "", servers) : null;
  const disabled = !!disabledProp || !!offline;
  const disabledReason = offline ? t("remote.chat.composer_offline", { server: offline.server }) : reasonProp;
  // Kept by conversation (unsent): the box starts with what was left in it.
  const [kept] = useState(() => (conversation ? unsent.get(conversation.id) : undefined));
  const [text, setText] = useState(kept?.text ?? initialText ?? "");
  useEffect(() => void (initialText && setText(initialText)), [initialText]);
  const [mentions, setMentions] = useState<string[]>(kept?.mentions ?? []);
  const [images, setImages] = useState<Img[]>(kept?.images ?? []);
  const id = conversation?.id;
  useEffect(() => {
    if (!id) return;
    if (text || images.length) unsent.set(id, { text, mentions, images });
    else unsent.delete(id);
  }, [id, text, mentions, images]);
  const [caret, setCaret] = useState(0);
  const pendingCaret = useRef<number | null>(null);
  const [active, setActive] = useState(0);
  const [dismissed, setDismissed] = useState<string | null>(null); // the token the menu was closed on
  const [dragOver, setDragOver] = useState(false);
  // Why an image or a mention was not taken: a toast that goes by itself.
  const flash = (msg: string) => void toast("warning", msg);
  const [stopping, setStopping] = useState(false);
  // A new turn starts clean: Stop works once per turn, so a second press cannot
  // cancel the next one.
  useEffect(() => {
    if (!busy) setStopping(false);
  }, [busy]);
  const stop = () => {
    if (stopping || !onCancel) return;
    setStopping(true);
    onQueue?.({ type: "pause" }); // what is queued waits for "Send next"
    onCancel();
  };
  const box = useRef<HTMLTextAreaElement>(null);
  const backdrop = useRef<HTMLDivElement>(null);
  useEffect(() => box.current?.focus(), [conversation?.id]);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 240)}px`;
    if (pendingCaret.current !== null) {
      el.setSelectionRange(pendingCaret.current, pendingCaret.current);
      setCaret(pendingCaret.current);
      pendingCaret.current = null;
    }
    if (backdrop.current) backdrop.current.scrollTop = el.scrollTop;
  }, [text]);
  const put = (next: string, nextMentions: string[], at = next.length) => {
    pendingCaret.current = at;
    setText(next);
    setMentions(nextMentions);
  };

  // ↑/↓: the prompts sent in this folder.
  const [history, setHistory] = useState<HistoryEntry[]>([]);
  useEffect(() => setHistory(root ? loadHistory(root) : []), [root]);
  const nav = useRef<Nav>({ index: null, draft: { text: "" } });
  const recalled = useRef<string | null>(null);
  const rememberPrompt = (prompt: string, m: string[]) => {
    nav.current = { index: null, draft: { text: "" } };
    recalled.current = null;
    if (!root) return;
    const next = remember(history, { text: prompt, mentions: pruneMentions(prompt, m) });
    setHistory(next);
    saveHistory(root, next);
  };

  // The "/" and "@" menus, for the token at the caret.
  const slash = commands !== undefined ? slashAt(text, caret) : null;
  const mention = !slash && root ? mentionAt(text, caret) : null;
  const token = slash ?? mention;
  const tokenKey = token && `${slash ? "/" : "@"}${token.start}:${token.query}`;
  const cmdList = slash && commands ? rankCommands(commands, slash.query, !leads(text, slash.start)) : [];
  // A command nothing matches leaves no menu, so Enter sends; a prompt just
  // recalled with ↑ leaves the arrows to the history.
  const menuOpen = tokenKey !== null && dismissed !== tokenKey && recalled.current !== text && !(slash && commands?.length && !cmdList.length);
  useEffect(() => void (tokenKey === null && setDismissed(null)), [tokenKey]);
  const { hits, loading, partial, failed } = useMentionSearch(root ?? "", menuOpen && mention ? mention.query : null);
  const rows = slash ? commandRows(cmdList) : mention ? pathRows(hits) : [];
  useEffect(() => setActive(0), [slash?.query, mention?.query, hits]);
  const pick = (i: number) => {
    if (slash) {
      const c = cmdList[i];
      if (!c) return;
      const r = insertCommand(text, slash, c.name);
      put(r.text, mentions, r.caret);
    } else if (mention) {
      const h = hits[i];
      if (!h) return;
      const r = insertMention(text, mention.start, caret, h.path);
      put(r.text, [...new Set([...mentions, h.path])], r.caret);
    }
  };
  // A path dropped from the file tree: a mention at the caret, after a space.
  const mentionAtCaret = (path: string) => {
    const at = box.current?.selectionStart ?? text.length;
    const pre = at > 0 && !/\s/.test(text[at - 1]) ? " " : "";
    const withSpace = text.slice(0, at) + pre + text.slice(at);
    const r = insertMention(withSpace, at + pre.length, at + pre.length, path);
    put(r.text, [...new Set([...mentions, path])], r.caret);
    box.current?.focus();
  };
  const cmdHint = (() => {
    const m = /^\/(\S+)\s$/.exec(text);
    return m ? commands?.find((c) => c.name === m[1])?.input?.hint : undefined;
  })();
  const stray = commands ? strayCommand(text, commands) : undefined;

  // Images: pasted or dropped, checked here as the Go side checks them again.
  const addImages = async (files: { blob: Blob; name: string; type: string; size: number }[]) => {
    if (!imagesAllowed) return flash(imagesReason ?? t("chat.images.unsupported"));
    let count = images.length;
    const added: Img[] = [];
    for (const f of files) {
      const why = imageProblem(f, count);
      if (why) {
        flash(why);
        continue;
      }
      const parts = splitDataURL(await readDataURL(f.blob).catch(() => ""));
      if (!parts) continue;
      added.push({ id: crypto.randomUUID(), name: f.name || t("chat.images.default_name"), mimeType: parts.mimeType, data: parts.data, size: f.size });
      count++;
    }
    if (added.length) setImages((im) => [...im, ...added].slice(0, MAX_IMAGES));
  };
  const onPaste = (e: React.ClipboardEvent<HTMLTextAreaElement>) => {
    const files = [...e.clipboardData.items]
      .filter((i) => i.kind === "file" && i.type.startsWith("image/"))
      .map((i) => i.getAsFile())
      .filter((f): f is File => !!f);
    if (!files.length) return;
    if (!e.clipboardData.types.includes("text/plain")) e.preventDefault(); // an image alone: nothing to type
    void addImages(files.map((f) => ({ blob: f, name: f.name, type: f.type, size: f.size })));
  };
  const onDrop = (e: React.DragEvent<HTMLDivElement>) => {
    setDragOver(false);
    const d = readPathDrag(e.dataTransfer);
    if (d) {
      e.preventDefault();
      if (!root) flash(t("chat.mentions.no_folder"));
      else if (d.root !== root) flash(t("chat.mentions.other_folder"));
      else mentionAtCaret(d.path);
      return;
    }
    const files = [...e.dataTransfer.files].filter((f) => f.type.startsWith("image/"));
    if (files.length) {
      e.preventDefault();
      void addImages(files.map((f) => ({ blob: f, name: f.name, type: f.type, size: f.size })));
    }
  };
  // Finder drops reach the page as paths (Wails' file drop): a file of this
  // folder becomes an image (when the agent takes them) or a mention; one
  // from elsewhere is refused, since only the folder's files can be read.
  const dropRef = useRef<(files: string[]) => void>(() => {});
  dropRef.current = (files) => {
    if (!root) return flash(t("chat.mentions.no_folder"));
    for (const abs of files) {
      const rel = relInRoot(root, abs);
      if (!rel) {
        flash(t("chat.images.drop_outside"));
        continue;
      }
      if (imagesAllowed && /\.(png|jpe?g|gif|webp)$/i.test(rel)) {
        Files.Image(root, rel).then(
          (url) => {
            const parts = splitDataURL(url);
            if (parts) void addImages([{ blob: new Blob([Uint8Array.from(atob(parts.data), (c) => c.charCodeAt(0))], { type: parts.mimeType }), name: rel.split("/").pop() ?? rel, type: parts.mimeType, size: Math.floor((parts.data.length * 3) / 4) }]);
          },
          (err) => toastError(err),
        );
      } else mentionAtCaret(rel);
    }
  };
  useEffect(() => {
    if (!root) return;
    return Events.On("files-dropped", (ev: { data: FinderDrop }) => {
      if (ev.data?.details?.attributes?.["data-composer-drop"] === root && ev.data.files?.length) dropRef.current(ev.data.files);
    });
  }, [root]);

  const canQueue = !!conversation && !!onQueue;
  const hasContent = !!text.trim() || images.length > 0;
  const clear = () => {
    setText("");
    setMentions([]);
    setImages([]);
    setDismissed(null);
  };
  const send = async () => {
    const msg = text.trim();
    if (!hasContent || disabled) return;
    const m = pruneMentions(msg, mentions);
    const imgs = images;
    if (busy) {
      if (!canQueue) return;
      onQueue!({ type: "enqueue", item: { id: crypto.randomUUID(), text: msg, mentions: m, images: imgs } });
      rememberPrompt(msg, m);
      clear();
      return;
    }
    clear();
    rememberPrompt(msg, m);
    try {
      await onSend(msg, draftExtra(msg, m, imgs));
    } catch (err) {
      // Kept too: another conversation may be on screen by now.
      if (id) unsent.set(id, { text: msg, mentions: m, images: imgs });
      setText(msg);
      setMentions(m);
      setImages(imgs);
      toastError(err);
    }
  };
  const blocked = sendBlockedReason({ text: hasContent ? "x" : "", busy: false, disabledReason: disabled ? disabledReason ?? t("chat.composer.unavailable") : undefined });
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    const composing = e.nativeEvent.isComposing;
    if (menuOpen && !composing) {
      if ((e.key === "ArrowDown" || e.key === "ArrowUp") && rows.length) {
        e.preventDefault();
        setActive((a) => (a + (e.key === "ArrowDown" ? 1 : -1) + rows.length) % rows.length);
        return;
      }
      if (((e.key === "Enter" && !e.shiftKey) || e.key === "Tab") && rows.length) {
        e.preventDefault();
        pick(active);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        setDismissed(tokenKey);
        return;
      }
    }
    const el = e.currentTarget;
    if (
      wantsHistory({ key: e.key, text, caretStart: el.selectionStart, caretEnd: el.selectionEnd, navigating: nav.current.index !== null, unchanged: recalled.current === text, popover: menuOpen && rows.length > 0, composing })
    ) {
      const r = step(history, nav.current, e.key === "ArrowUp" ? "up" : "down", { text, mentions });
      if (r) {
        e.preventDefault();
        nav.current = r.nav;
        recalled.current = r.entry.text;
        put(r.entry.text, pruneMentions(r.entry.text, r.entry.mentions ?? []));
        return;
      }
    }
    if (shouldEscStop({ key: e.key, draft: text, busy: busy && !!conversation, stopping, canStop: !!onCancel, composing })) {
      e.preventDefault();
      stop();
      return;
    }
    if (e.key === "Enter" && !e.shiftKey && !composing) {
      e.preventDefault();
      void send();
    }
  };

  return (
    <div className="mx-auto w-full max-w-3xl px-6 pb-5">
      {conversation && (busy || !!queue?.items.length) && <RunningPill conversation={conversation} busy={busy} queued={queue?.items.length ?? 0} stopping={stopping} />}
      {offline && (
        <div role="status" className="mb-1.5 px-2 text-2xs text-muted-fg">
          {t("remote.chat.composer_offline", { server: offline.server })}
        </div>
      )}
      {queue && onQueue && <QueuePanel queue={queue} onAction={onQueue} />}
      <div className="relative">
      {menuOpen &&
        (slash ? (
          <ComposerMenu
            title={t("chat.commands.title")}
            rows={rows}
            active={active}
            empty={t(commands ? "chat.commands.none" : "chat.commands.not_started")}
            onPick={pick}
            onHover={setActive}
          />
        ) : (
          <ComposerMenu
            title={t("chat.mentions.title")}
            rows={rows}
            active={active}
            loading={loading}
            empty={t(loading ? "chat.mentions.searching" : failed ? "chat.mentions.failed" : "chat.mentions.none")}
            note={partial ? t("chat.mentions.partial") : undefined}
            onPick={pick}
            onHover={setActive}
          />
        ))}
      <div
        className={`rounded-2xl border bg-card shadow-lg shadow-black/30 focus-within:border-accent ${dragOver ? "border-accent" : "border-line-strong"}`}
        data-file-drop-target
        data-composer-drop={root ?? ""}
        onDragOver={(e) => {
          const types = e.dataTransfer.types;
          if (types.includes(PATH_DRAG_TYPE) || types.includes("Files")) {
            e.preventDefault();
            e.dataTransfer.dropEffect = "copy";
            setDragOver(true);
          }
        }}
        onDragLeave={() => setDragOver(false)}
        onDrop={onDrop}
      >
        {header}
        <ImageStrip images={images} onRemove={(id) => setImages((im) => im.filter((i) => i.id !== id))} />
        <div className="relative">
          {mentions.length > 0 && <MentionBackdrop ref={backdrop} text={text} mentions={mentions} className={boxPad} />}
          <textarea
            ref={box}
            rows={1}
            value={text}
            onChange={(e) => {
              const next = e.target.value;
              setText(next);
              setMentions((m) => pruneMentions(next, m));
              setCaret(e.target.selectionStart);
            }}
            onSelect={(e) => setCaret(e.currentTarget.selectionStart)}
            onScroll={(e) => backdrop.current && (backdrop.current.scrollTop = e.currentTarget.scrollTop)}
            onKeyDown={onKey}
            onPaste={onPaste}
            aria-autocomplete="list"
            aria-expanded={menuOpen}
            placeholder={busy && canQueue && !stopping ? t("chat.composer.queue_placeholder") : composerPlaceholder({ hasConversation: !!conversation, busy, stopping, noAgent })}
            className={`relative block max-h-60 w-full resize-none break-words bg-transparent ${boxPad} outline-none placeholder:text-muted-fg/70`}
          />
        </div>
        {cmdHint && <div className="px-4 pb-1 font-mono text-2xs text-accent-soft">{t("chat.commands.input", { hint: cmdHint })}</div>}
        {stray && <div role="status" className="px-4 pb-1 text-2xs text-muted-fg">{t("chat.commands.stray", { name: stray })}</div>}
        <div className="flex items-center gap-2 px-3 pb-2.5">
          <AttachButton
            allowed={!!imagesAllowed && !disabled}
            reason={imagesReason ?? t("chat.images.unsupported")}
            onFiles={(files) => void addImages(files.map((f) => ({ blob: f, name: f.name, type: f.type, size: f.size })))}
          />
          {conversation && (
            <span className="flex min-w-0 items-center gap-1.5 text-2xs text-muted-fg" title={conversation.agent}>
              {conversation.agentId && <AgentLogo id={conversation.agentId} className="size-3.5" />}
              {/* The brand (Claude, Codex…); what the adapter calls itself, with its version, is the tooltip. */}
              <span className="truncate">{conversation.agentId ? brandFor(conversation.agentId).name : conversation.agent}</span>
            </span>
          )}
          {conversation && <ModelPill conversation={conversation} />}
          <span className="ml-auto" />
          {conversation && <ContextRing conversation={conversation} />}
          {conversation && <ModeShield conversation={conversation} />}
          {busy && canQueue && hasContent && (
            <button
              type="button"
              aria-label={t("chat.queue.queue")}
              title={t("chat.queue.queue")}
              onClick={() => void send()}
              className="flex size-7 items-center justify-center rounded-full bg-accent text-white hover:bg-accent/90"
            >
              <ArrowUp className="size-4" />
            </button>
          )}
          {busy ? (
            <button
              type="button"
              aria-label={t(stopping ? "chat.composer.stopping" : "chat.composer.stop")}
              title={t(stopping ? "chat.composer.stopping" : "chat.composer.stop_turn")}
              disabled={stopping}
              onClick={stop}
              className="flex size-7 items-center justify-center rounded-full bg-fg text-bg hover:bg-fg/80 disabled:cursor-default disabled:bg-muted disabled:text-muted-fg"
            >
              {stopping ? <LoaderCircle className="size-3.5 animate-spin" /> : <Square className="size-3 fill-current" />}
            </button>
          ) : (
            <button
              type="button"
              aria-label={blocked ? t("chat.composer.send_blocked", { reason: blocked }) : t("chat.composer.send")}
              title={blocked ?? t("chat.composer.send_enter")}
              disabled={!!blocked}
              onClick={() => void send()}
              className="flex size-7 items-center justify-center rounded-full bg-accent text-white hover:bg-accent/90 disabled:bg-muted disabled:text-muted-fg"
            >
              <ArrowUp className="size-4" />
            </button>
          )}
        </div>
      </div>
      </div>
      {conversation && <Footer conversation={conversation} />}
    </div>
  );
}

// Above the box while a turn runs or follow-ups wait: "2 running · 1 queued"
// (the turn's tool calls still going, else that it is working; the queue).
function RunningPill({ conversation, busy, queued, stopping }: { conversation: Conversation; busy: boolean; queued: number; stopping: boolean }) {
  const t = useT();
  const n = running(conversation.items);
  const parts: string[] = [];
  if (busy) parts.push(stopping ? t("chat.composer.stopping") : n > 0 ? t("chat.pending.running", { count: n }) : t("chat.status.working"));
  if (queued > 0) parts.push(t("chat.pending.queued", { count: queued }));
  return (
    <div className="mb-2 flex justify-center">
      <span role="status" className="flex items-center gap-1.5 rounded-full border border-line bg-card px-3 py-1 text-xs text-muted-fg">
        {busy && <LoaderCircle className="size-3 animate-spin" />}
        {parts.join(" · ")}
      </span>
    </div>
  );
}

// Where the conversation runs: this computer, its folder (the full path in
// its tooltip; the main checkout or a linked worktree), the folder's branch.
function Footer({ conversation }: { conversation: Conversation }) {
  const t = useT();
  const [machine, setMachine] = useState("");
  const [checkout, setCheckout] = useState<CheckoutInfo | null>(null);
  useEffect(() => void Files.Machine().then(setMachine, () => {}), []);
  // The agent may switch branches: read again whenever a turn ends.
  useEffect(() => void Files.Checkout(conversation.root).then(setCheckout, () => setCheckout(null)), [conversation.root, conversation.busy]);
  const folder = conversation.root.replace(/\/+$/, "").split("/").pop() || conversation.root;
  const kind = checkoutKind(checkout);
  return (
    // Each item keeps what it needs and goes to the next line when it does not
    // fit, so none is drawn over another and each shortens only on its own.
    <div className="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-0.5 px-2 text-2xs text-muted-fg select-text">
      {machine && (
        <span className="flex max-w-full min-w-0 items-center gap-1" title={machine}>
          <Monitor className="size-3 shrink-0" />
          <span className="truncate">{machine}</span>
        </span>
      )}
      <span className="flex max-w-full min-w-0 items-center gap-1" title={placeText(conversation.root)}>
        <FolderOpen className="size-3 shrink-0" />
        <span className="truncate">{folder}</span>
        {kind && <span className="shrink-0 rounded bg-muted/70 px-1 text-muted-fg">{t(kind === "worktree" ? "chat.footer.worktree" : "chat.footer.main")}</span>}
      </span>
      {checkout?.branch && (
        <span className="flex max-w-full min-w-0 items-center gap-1" title={checkout.branch}>
          <GitBranch className="size-3 shrink-0" />
          <span className="truncate">{checkout.branch}</span>
        </span>
      )}
    </div>
  );
}

// A conversation not started yet: pick the project and the agent (only those
// connected on this machine, see AgentPicker), write the first message;
// sending starts the agent and sends it. A prompt given with the tab (the "+"
// menu's) is sent once, as the draft opens; if it does not go, it waits in the
// box with the reason.
export function NewThread({
  workspaces,
  root,
  agent: picked,
  effort: pickedEffort,
  prompt,
  defaultAgent = "",
  onRoot,
  onStart,
  onPromptTaken,
  onTerminal,
  servers = [],
}: {
  workspaces: Workspace[];
  root: string;
  agent?: string;
  effort?: string;
  prompt?: string;
  defaultAgent?: string;
  onRoot: (root: string) => void;
  onStart: (agent: string, text: string, effort?: string, extra?: SendExtra) => Promise<void>;
  onPromptTaken?: () => void;
  onTerminal?: (agentId: string) => void;
  // The saved servers: a folder on one is named with its server.
  servers?: readonly ServerInfo[];
}) {
  const t = useT();
  const project = workspaces.find((w) => w.root === root);
  const serverOf = (r: string) => (parseRoot(r).host === "local" ? "" : hostLabel(parseRoot(r).host, servers));
  const [agent, setAgent] = useState(() => picked || localStorageGet("orch.agent") || defaultAgent);
  const [effort, setEffort] = useState(pickedEffort ?? "");
  useEffect(() => void (picked && (setAgent(picked), setEffort(pickedEffort ?? ""))), [picked, pickedEffort]);
  const [busy, setBusy] = useState(false);
  const [choosing, setChoosing] = useState(false);
  const [draft, setDraft] = useState("");
  const { agents } = useConnectedAgents(project?.root ?? "");
  const { id: agentId, model } = splitSpec(agent);
  const chosen = agents?.find((a) => a.id === agentId);
  // The remembered agent is not connected here (or no chat can start it): the
  // default, else the first that can.
  useEffect(() => {
    if (!agents || (chosen && !chosen.chatError)) return;
    const usable = agents.filter((a) => !a.chatError);
    const next = usable.find((a) => a.id === splitSpec(defaultAgent).id) ?? usable[0];
    setAgent(next ? (next.id === splitSpec(defaultAgent).id ? defaultAgent : next.id) : "");
    setEffort("");
  }, [agents, chosen, defaultAgent]);

  const run = async (spec: string, text: string, eff: string, extra?: SendExtra) => {
    setBusy(true);
    try {
      localStorageSet("orch.agent", spec);
      await onStart(spec, text, eff || undefined, extra);
    } finally {
      setBusy(false);
    }
  };
  const taken = useRef("");
  useEffect(() => {
    if (!prompt || !project || taken.current === prompt) return;
    taken.current = prompt;
    onPromptTaken?.();
    const spec = picked || agent;
    run(spec, prompt, pickedEffort ?? "").catch((err) => (toastError(err), setDraft(prompt)));
  }, [prompt, project?.root]);

  const header = (
    <div className="relative flex flex-wrap items-center gap-2 border-b border-line px-3 py-2 text-2xs text-muted-fg">
      <select aria-label={t("chat.new.folder")} value={root} onChange={(e) => onRoot(e.target.value)} className="max-w-56 truncate rounded-md bg-muted/70 px-2 py-1 text-fg outline-none focus-visible:outline-2 focus-visible:outline-solid focus-visible:outline-accent">
        {!project && <option value={root}>{parseRoot(root).path.split("/").pop()}</option>}
        {workspaces.map((w) => (
          <option key={w.root} value={w.root}>
            {serverOf(w.root) ? `${serverOf(w.root)}: ${w.name}` : w.name}
          </option>
        ))}
      </select>
      <button
        type="button"
        aria-label={t("chat.new.agent")}
        aria-haspopup="listbox"
        aria-expanded={choosing}
        disabled={!project}
        onMouseDown={(e) => e.stopPropagation()}
        onClick={() => setChoosing((c) => !c)}
        className="group/agent flex max-w-72 items-center gap-1.5 rounded-md bg-muted/70 px-2 py-1 text-fg outline-none focus-visible:ring-2 focus-visible:ring-accent hover:bg-muted disabled:opacity-50"
      >
        {agentId ? <AgentLogo id={agentId} className="size-3.5" /> : null}
        <span className="truncate">{agentId ? brandFor(agentId).name : agents === null ? "…" : t("chat.picker.choose")}</span>
        {(model || effort) && <span className="truncate font-mono text-muted-fg">{[model, effort].filter(Boolean).join(" · ")}</span>}
        <ChevronDown className="size-3 shrink-0 text-muted-fg" />
      </button>
      {busy && (
        <span className="flex items-center gap-1">
          <LoaderCircle className="size-3 animate-spin" /> {t("chat.new.starting", { agent: agentId ? brandFor(agentId).name : agent })}
        </span>
      )}
      {choosing && project && (
        <AgentPicker
          className="absolute bottom-full left-2 mb-2"
          root={project.root}
          serverName={serverOf(project.root) || undefined}
          defaultSpec={agent || defaultAgent}
          chatLabel={t("chat.picker.use")}
          onClose={() => setChoosing(false)}
          onChat={(s) => {
            setAgent(s.spec);
            setEffort(s.effort);
            setChoosing(false);
          }}
          onTerminal={onTerminal && ((a) => (setChoosing(false), onTerminal(a.id)))}
        />
      )}
    </div>
  );

  return (
    <div className="flex h-full flex-col justify-end">
      <div className="mx-auto mb-6 max-w-3xl px-6 text-center">
        <h2 className="text-2xl font-semibold tracking-tight">{t("chat.new.title")}</h2>
        <p className="mt-1 text-sm text-muted-fg">{withPlace(t("chat.new.works_in"), project ? <span className="font-mono">{placeText(project.root)}</span> : t("chat.new.the_project"))}</p>
      </div>
      <Composer
        busy={busy}
        disabled={!project || !agentId || !!chosen?.chatError}
        disabledReason={!project ? t("chat.composer.select_folder") : chosen?.chatError || t("chat.composer.select_agent")}
        noAgent={!agentId}
        header={header}
        initialText={draft}
        root={project?.root}
        commands={null}
        imagesAllowed={false}
        imagesReason={t("chat.images.not_started")}
        onSend={(text, extra) => run(agent, text, effort, extra)}
      />
    </div>
  );
}

// A translated sentence with "{place}" where a node goes (the folder, in mono).
function withPlace(text: string, place: React.ReactNode) {
  const [before, after = ""] = text.split("{place}");
  return (
    <>
      {before}
      {place}
      {after}
    </>
  );
}

function localStorageGet(key: string): string {
  try {
    return localStorage.getItem(key) ?? "";
  } catch {
    return "";
  }
}
function localStorageSet(key: string, value: string) {
  try {
    localStorage.setItem(key, value);
  } catch {
    // remembering the agent is a convenience
  }
}
