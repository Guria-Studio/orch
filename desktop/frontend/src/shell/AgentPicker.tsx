import { useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState, type CSSProperties, type KeyboardEvent } from "react";
import { Check, ChevronRight, LoaderCircle, MessageSquare, Search, Settings, SquareTerminal } from "lucide-react";
import { ChatService } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { brandFor } from "../agentBrand";
import { fmt, useT } from "../i18n";
import { causeOf, errorText as codedErrorText } from "../coded";
import { toastError } from "../toasts";
import { parseRoot } from "../hosts";
import { openHome } from "../remoteTerminals";
import { defaultIndex, filterAgents, lastKnownOptions, OPEN_AGENT_SETTINGS_EVENT, pickerKey, placeBeside, specFor, usable, type Choice, type PickerAgent } from "../agentPicker";


// An agent's mark: its Simple Icons path in the text color (its brand color
// on hover of a group/agent row, or when colored), else a neutral monogram.
export function AgentLogo({ id, className = "size-4", colored = false }: { id: string; className?: string; colored?: boolean }) {
  const b = brandFor(id);
  if (b.path) {
    const style = { ["--brand" as string]: b.accent ?? "currentColor", color: colored && b.accent ? b.accent : undefined } as CSSProperties;
    return (
      <svg viewBox="0 0 24 24" role="img" aria-label={b.name} style={style} className={`shrink-0 fill-current group-hover/agent:text-[var(--brand)] ${className}`}>
        <title>{b.name}</title>
        <path d={b.path} />
      </svg>
    );
  }
  return (
    <span role="img" aria-label={b.name} title={b.name} className={`inline-flex shrink-0 items-center justify-center rounded-[4px] border border-line-strong bg-muted text-[8px] leading-none font-semibold text-fg/80 ${className}`}>
      {b.monogram}
    </span>
  );
}

// The agents on this machine a conversation in root can use; null while they
// are looked up. A lookup that fails is a toast and leaves none.
export function useConnectedAgents(root: string, enabled = true) {
  const [agents, setAgents] = useState<PickerAgent[] | null>(null);
  useEffect(() => {
    if (!enabled) return;
    if (!root) {
      setAgents([]);
      return;
    }
    let live = true;
    setAgents(null);
    ChatService.ConnectedAgents(root).then(
      (list) => live && setAgents(list ?? []),
      (err) => live && (setAgents([]), toastError(err)),
    );
    return () => {
      live = false;
    };
  }, [root, enabled]);
  return { agents };
}

// The refusal of a chat on a server whose agent is installed but not logged in
// there (FR-45): its text names the login command, and one click opens a
// terminal on that server to run it. The agents use the server's own logins.
// It stays in the picker, beside its button; a terminal that does not open is
// a toast.
export function LoginOffer({ error, server, serverName, onOpened }: { error: unknown; server: string; serverName?: string; onOpened?: (id: string) => void }) {
  const t = useT();
  const open = () => openHome(server, 80, 24).then((id) => onOpened?.(id), (e) => void toastError(e));
  return (
    <div role="alert" className="px-2 py-2 text-xs">
      <p className="text-fg">{codedErrorText(error)}</p>
      <button type="button" onClick={open} className="mt-1.5 flex items-center gap-1.5 rounded-md border border-line-strong px-2 py-1 hover:bg-white/[0.06]">
        <SquareTerminal className="size-3.5" /> {t("remote.chat.open_terminal", { server: serverName || server })}
      </button>
    </div>
  );
}

export type ChatStart = { agent: PickerAgent; spec: string; effort: string; prompt: string };

// The picker's state: the rows the query leaves, the selection, the submenu
// and what it chose. key() is for the search box's onKeyDown.
export function usePicker(agents: PickerAgent[] | null, query: string, defaultSpec: string) {
  const rows = useMemo(() => filterAgents(agents ?? [], query), [agents, query]);
  const [active, setActive] = useState(0);
  useEffect(() => setActive(defaultIndex(rows, defaultSpec)), [rows, defaultSpec]);
  const agent: PickerAgent | undefined = rows[Math.min(active, rows.length - 1)];
  const lastKnown = useMemo(() => (agent ? lastKnownOptions(agent.id) : null), [agent?.id]);
  const [open, setOpen] = useState(false);
  const [model, setModel] = useState("");
  const [effort, setEffort] = useState("");
  const [prompt, setPrompt] = useState("");
  useEffect(() => {
    setOpen(false);
    setModel("");
    setEffort("");
  }, [agent?.id]);
  const start = (): ChatStart | null => (agent && !agent.chatError ? { agent, spec: specFor(agent.id, model), effort, prompt: prompt.trim() } : null);
  const key = (e: KeyboardEvent<HTMLElement>): "chat" | "terminal" | "close" | undefined => {
    const r = pickerKey({ key: e.key, meta: e.metaKey || e.ctrlKey }, { active, count: rows.length, open, details: !!lastKnown });
    if (!r.handled || e.nativeEvent.isComposing) return undefined;
    e.preventDefault();
    // A menu around the picker closes on its own Escape: only the last one
    // (no submenu open) reaches it.
    if (r.action !== "close") e.stopPropagation();
    setActive(r.active);
    setOpen(r.open);
    return r.action;
  };
  return { agents, rows, active, setActive, agent, lastKnown, open, setOpen, model, setModel, effort, setEffort, prompt, setPrompt, start, key };
}
export type Picker = ReturnType<typeof usePicker>;

// The list of agents, the optional first prompt, the two actions and the way
// to Settings; the submenu (models and efforts a past session offered) opens
// beside it, on `side`, only when there is such data.
export function AgentMenu({
  p,
  defaultSpec,
  root,
  heading,
  withPrompt,
  side = "right",
  chatLabel,
  onChat,
  onTerminal,
  onManage,
}: {
  p: Picker;
  defaultSpec: string;
  root: string;
  heading?: string; // "Agents on {server}" for a remote folder
  withPrompt?: boolean;
  side?: "left" | "right";
  chatLabel?: string;
  onChat: (s: ChatStart) => void;
  onTerminal?: (agent: PickerAgent) => void;
  onManage: () => void;
}) {
  const t = useT();
  chatLabel ??= t("chat.picker.start_chat");
  const defaultId = defaultSpec.split("/")[0];
  const list = useRef<HTMLUListElement>(null);
  useEffect(() => {
    list.current?.querySelector<HTMLElement>(`[data-index="${p.active}"]`)?.scrollIntoView({ block: "nearest" });
  }, [p.active]);
  const chat = () => {
    const s = p.start();
    if (s) onChat(s);
  };
  const terminal = () => p.agent?.terminal && onTerminal?.(p.agent);

  if (!root) return <div className="px-2 py-2 text-xs text-muted-fg">{t("chat.picker.no_folder")}</div>;
  if (p.agents === null)
    return (
      <div className="flex items-center gap-2 px-2 py-2 text-xs text-muted-fg">
        <LoaderCircle className="size-3.5 animate-spin" /> {t("chat.picker.loading")}
      </div>
    );
  if (!p.agents.some(usable))
    return (
      <div className="px-2 py-2 text-xs">
        <div className="font-medium text-fg">{t("chat.picker.empty_title")}</div>
        <p className="mt-1 text-muted-fg">{t("chat.picker.empty_body")}</p>
        <ManageLink onManage={onManage} />
      </div>
    );

  const agent = p.agent;
  return (
    <div className="relative">
      {heading && <div className="px-2 pb-1 text-2xs text-muted-fg">{heading}</div>}
      <ul ref={list} role="listbox" aria-label={t("chat.picker.choose")} className="max-h-72 overflow-y-auto">
        {p.rows.map((a, i) => {
          const selected = i === p.active;
          const hasDetails = selected ? !!p.lastKnown : !!lastKnownOptions(a.id);
          return (
            <li key={a.id} role="option" aria-selected={selected} data-index={i}>
              <div
                onMouseEnter={() => p.setActive(i)}
                className={`group/agent flex w-full items-center gap-2 rounded px-2 py-1.5 text-[13px] ${selected ? "bg-white/[0.07]" : ""}`}
              >
                <button
                  type="button"
                  title={a.chatError ? `${a.name}: ${a.chatError}` : `${t("chat.picker.start_chat")} · ${a.name}`}
                  onClick={() => (p.setActive(i), a.chatError ? a.terminal && onTerminal?.(a) : onChat({ agent: a, spec: specFor(a.id, selected ? p.model : ""), effort: selected ? p.effort : "", prompt: p.prompt.trim() }))}
                  className="flex min-w-0 flex-1 items-center gap-2 text-left"
                >
                  <AgentLogo id={a.id} colored={selected} />
                  {/* The name matters more than what follows it: the rest shortens first. */}
                  <span className="max-w-full shrink-0 truncate font-medium">{a.name}</span>
                  <span className="min-w-0 truncate text-2xs text-muted-fg" title={a.chatError || `ACP · ${a.via}`}>
                    {a.chatError ? t("chat.picker.terminal_only") : a.via === "acp.agents" ? "ACP · acp.agents" : `ACP · ${a.via}`}
                  </span>
                  {a.id === defaultId && <span title={t("chat.picker.default")} className="min-w-0 truncate rounded border border-line-strong px-1 text-2xs text-muted-fg">{t("chat.picker.default")}</span>}
                </button>
                {hasDetails && (
                  <button
                    type="button"
                    aria-label={`${t("chat.picker.models")}: ${a.name}`}
                    title={`${t("chat.picker.models")} · ${t("chat.picker.effort")}`}
                    onClick={() => (p.setActive(i), p.setOpen(!(selected && p.open)))}
                    className="ml-auto flex size-5 shrink-0 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg"
                  >
                    <ChevronRight className="size-3.5" />
                  </button>
                )}
              </div>
            </li>
          );
        })}
        {p.rows.length === 0 && <li className="px-2 py-1.5 text-xs text-muted-fg">{t("chat.picker.no_match")}</li>}
      </ul>

      {agent && (
        <div className="mt-1 space-y-1.5 border-t border-line px-1 pt-1.5">
          {withPrompt && (
            <textarea
              rows={2}
              value={p.prompt}
              onChange={(e) => p.setPrompt(e.target.value)}
              onKeyDown={(e) => {
                if (e.key !== "Enter" || e.shiftKey || e.nativeEvent.isComposing) return;
                e.preventDefault();
                if (e.metaKey || e.ctrlKey) terminal();
                else chat();
              }}
              placeholder={t("chat.picker.prompt")}
              aria-label={t("chat.picker.prompt")}
              className="block w-full resize-none rounded-md border border-line bg-bg/60 px-2 py-1.5 text-xs outline-none placeholder:text-muted-fg/70 focus:border-accent"
            />
          )}
          {(p.model || p.effort) && (
            <div className="truncate px-1 font-mono text-2xs text-muted-fg">
              {[p.lastKnown?.models.find((m) => m.value === p.model)?.name || p.model, p.lastKnown?.efforts.find((m) => m.value === p.effort)?.name || p.effort].filter(Boolean).join(" · ")}
            </div>
          )}
          <div className="flex flex-wrap gap-1.5">
            {onTerminal && (
              <button
                type="button"
                disabled={!agent.terminal}
                title={agent.terminal ? `${t("chat.picker.start_terminal")} (⌘↵)` : t("chat.picker.no_terminal")}
                onClick={terminal}
                className="flex flex-1 whitespace-nowrap items-center justify-center gap-1.5 rounded-md border border-line-strong px-2 py-1 text-xs hover:bg-white/[0.06] disabled:cursor-default disabled:opacity-40"
              >
                <SquareTerminal className="size-3.5" /> {t("chat.picker.start_terminal")}
              </button>
            )}
            <button
              type="button"
              disabled={!!agent.chatError}
              title={agent.chatError || `${chatLabel} (↵)`}
              onClick={chat}
              className="flex flex-1 whitespace-nowrap items-center justify-center gap-1.5 rounded-md bg-accent px-2 py-1 text-xs font-medium text-white hover:bg-accent/90 disabled:cursor-default disabled:bg-muted disabled:text-muted-fg"
            >
              <MessageSquare className="size-3.5" /> {chatLabel}
            </button>
          </div>
        </div>
      )}
      <ManageLink onManage={onManage} />

      {agent && p.open && p.lastKnown && (
        <Details
          side={side}
          name={agent.name}
          models={p.lastKnown.models}
          efforts={p.lastKnown.efforts}
          at={p.lastKnown.at}
          model={p.model}
          effort={p.effort}
          onModel={p.setModel}
          onEffort={p.setEffort}
        />
      )}
    </div>
  );
}

function ManageLink({ onManage }: { onManage: () => void }) {
  const t = useT();
  return (
    <button type="button" onClick={onManage} className="mt-1 flex w-full items-center gap-2 border-t border-line px-2 pt-1.5 pb-0.5 text-left text-xs text-muted-fg hover:text-fg">
      <Settings className="size-3.5" /> {t("chat.picker.manage")}
    </button>
  );
}

// The submenu: the models (searchable when there are many) and the efforts a
// past session with this agent offered, said to be just that.
function Details({
  side,
  name,
  models,
  efforts,
  at,
  model,
  effort,
  onModel,
  onEffort,
}: {
  side: "left" | "right";
  name: string;
  models: Choice[];
  efforts: Choice[];
  at: number;
  model: string;
  effort: string;
  onModel: (v: string) => void;
  onEffort: (v: string) => void;
}) {
  const t = useT();
  const [q, setQ] = useState("");
  const shown = models.filter((m) => `${m.name} ${m.value}`.toLowerCase().includes(q.trim().toLowerCase()));
  // Fixed, so that the pane the menu opens in does not clip it; placed again
  // whenever its size or the window's changes.
  const box = useRef<HTMLDivElement>(null);
  const [spot, setSpot] = useState<ReturnType<typeof placeBeside> | null>(null);
  const place = useCallback(() => {
    const el = box.current;
    if (!el?.parentElement) return;
    const next = placeBeside(el.parentElement.getBoundingClientRect(), { width: el.offsetWidth, height: el.scrollHeight + 2 }, { width: window.innerWidth, height: window.innerHeight }, side);
    setSpot((was) => (was && was.left === next.left && was.top === next.top && was.maxHeight === next.maxHeight ? was : next));
  }, [side]);
  useLayoutEffect(place);
  useEffect(() => {
    window.addEventListener("resize", place);
    return () => window.removeEventListener("resize", place);
  }, [place]);
  return (
    <div ref={box} style={spot ?? undefined} className="fixed z-50 w-64 overflow-y-auto rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50">
      {models.length > 0 && (
        <>
          {models.length > 6 && (
            <div className="flex items-center gap-1.5 px-2 py-1">
              <Search className="size-3.5 text-muted-fg" />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={`${t("chat.picker.search_models")} · ${name}`} aria-label={t("chat.picker.search_models")} className="w-full rounded bg-transparent text-xs outline-none placeholder:text-muted-fg focus-visible:bg-white/8" />
            </div>
          )}
          <div className="px-2 pt-1 text-2xs text-muted-fg">{t("chat.picker.models")}</div>
          <ul className="max-h-56 overflow-y-auto">
            {shown.map((m) => (
              <li key={m.value}>
                <button type="button" onClick={() => onModel(m.value === model ? "" : m.value)} className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-xs hover:bg-white/[0.06]">
                  <span className="truncate">{m.name || m.value}</span>
                  {m.value === model && <Check className="ml-auto size-3.5 shrink-0 text-accent-soft" />}
                </button>
              </li>
            ))}
          </ul>
        </>
      )}
      {efforts.length > 0 && (
        <>
          <div className="px-2 pt-1.5 text-2xs text-muted-fg">{t("chat.picker.effort")}</div>
          <div className="flex flex-wrap gap-1 px-1.5 py-1">
            {efforts.map((e) => (
              <button
                key={e.value}
                type="button"
                onClick={() => onEffort(e.value === effort ? "" : e.value)}
                className={`rounded px-1.5 py-0.5 text-2xs ${e.value === effort ? "bg-white/10 text-fg" : "text-muted-fg hover:text-fg"}`}
              >
                {e.name || e.value}
              </button>
            ))}
          </div>
        </>
      )}
      <p className="px-2 pt-1 pb-1 text-2xs text-muted-fg/80">{t("chat.picker.last_seen", { when: fmt.day(at) })}</p>
    </div>
  );
}

// The picker on its own: a search box over AgentMenu, as a popover (the new
// conversation's agent). Esc or a click outside closes it.
export function AgentPicker({
  root,
  defaultSpec,
  onChat,
  onTerminal,
  onClose,
  chatLabel,
  withPrompt,
  side,
  className = "",
  serverName,
  onTerminalOpened,
}: {
  root: string;
  defaultSpec: string;
  onChat: (s: ChatStart) => void | Promise<void>; // a rejection is shown here; a not-logged-in one offers a terminal on the server
  onTerminal?: (agent: PickerAgent) => void;
  onClose: () => void;
  chatLabel?: string;
  withPrompt?: boolean;
  side?: "left" | "right";
  className?: string;
  serverName?: string; // the display name of the folder's server
  onTerminalOpened?: (id: string) => void; // a terminal the login offer opened on the server
}) {
  const t = useT();
  const host = parseRoot(root).host;
  const [refusal, setRefusal] = useState<unknown>(null);
  // A refusal to log in on the server keeps its offer here; any other is a toast.
  const start = (s: ChatStart) => {
    setRefusal(null);
    Promise.resolve(onChat(s)).catch((err) => (host !== "local" && causeOf(err)?.code === "agent.not_logged_in" ? setRefusal(err) : toastError(err)));
  };
  const [q, setQ] = useState("");
  const { agents } = useConnectedAgents(root);
  const p = usePicker(agents, q, defaultSpec);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && onClose();
    window.addEventListener("mousedown", away);
    return () => window.removeEventListener("mousedown", away);
  }, [onClose]);
  const onKey = (e: KeyboardEvent<HTMLInputElement>) => {
    const action = p.key(e);
    if (action === "close") onClose();
    else if (action === "chat") {
      const s = p.start();
      if (s) start(s);
    } else if (action === "terminal" && p.agent?.terminal) onTerminal?.(p.agent);
  };
  return (
    <div ref={box} className={`z-50 w-80 max-w-[calc(100%-1rem)] rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50 ${className}`}>
      <div className="flex items-center gap-1.5 px-2 py-1">
        <Search className="size-3.5 text-muted-fg" />
        <input autoFocus value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} placeholder={t("chat.picker.search")} aria-label={t("chat.picker.search")} className="w-full rounded bg-transparent py-0.5 text-[13px] outline-none placeholder:text-muted-fg focus-visible:bg-white/8" />
      </div>
      <div className="mt-1 border-t border-line pt-1">
        <AgentMenu
          p={p}
          defaultSpec={defaultSpec}
          root={root}
          heading={host === "local" ? undefined : t("remote.agents.heading", { server: serverName || host })}
          withPrompt={withPrompt}
          side={side}
          chatLabel={chatLabel}
          onChat={start}
          onTerminal={onTerminal}
          onManage={() => (onClose(), window.dispatchEvent(new Event(OPEN_AGENT_SETTINGS_EVENT)))}
        />
        {refusal !== null && <LoginOffer error={refusal} server={host} serverName={serverName} onOpened={(id) => (setRefusal(null), onTerminalOpened?.(id))} />}

      </div>
    </div>
  );
}
