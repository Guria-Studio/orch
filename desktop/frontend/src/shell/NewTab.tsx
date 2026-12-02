import { useEffect, useRef, useState, type FormEvent, type KeyboardEvent as ReactKeyboardEvent } from "react";
import { Globe, MessageSquarePlus, Network, Plus, Puzzle, SquareTerminal } from "lucide-react";
import { parseBrowserInput } from "../browserUrl";
import { OPEN_AGENT_SETTINGS_EVENT } from "../agentPicker";
import { AgentMenu, useConnectedAgents, usePicker, type ChatStart } from "./AgentPicker";
import { useT } from "../i18n";

// What the "+" menu opens: a conversation with an agent (its model in the
// agent spec, an effort and a first prompt when picked), a terminal (running
// an agent's CLI when one is named), or a browser tab.
export type NewTabChoice =
  | { kind: "chat"; agent?: string; effort?: string; prompt?: string }
  | { kind: "browser"; url?: string }
  | { kind: "terminal"; agent?: string }
  | { kind: "skills" }
  | { kind: "vault" };

// The web address the menu's text stands for, or "" when it is not one (then
// it is an agent's name). Only http(s): see browserUrl.ts.
export function webURL(text: string): string {
  const r = parseBrowserInput(text);
  return r.ok && r.url !== "about:blank" ? r.url : "";
}

// The browser tab lives in BrowserView.tsx; App imports it from here.
export { BrowserView } from "./BrowserView";

// The "+" after the tabs, after Orca's: a search box, quick actions, then the
// agents the folder can talk to. Typing a URL and Enter opens it in a tab.
export function NewTabMenu({ root, defaultAgent = "", onPick }: { root: string; defaultAgent?: string; onPick: (c: NewTabChoice) => void }) {
  const t = useT();
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  // Only the agents whose CLI is on this machine (ChatService.ConnectedAgents).
  const { agents, error: agentsError } = useConnectedAgents(root, open);
  const picker = usePicker(agents, webURL(q) ? "" : q, defaultAgent);
  // The menu is fixed at the button: the tab strip scrolls sideways, and an
  // overflow box clips anything absolute inside it.
  const [at, setAt] = useState({ top: 0, left: 0 });
  const box = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    setQ("");
    picker.setPrompt("");
    const away = (e: MouseEvent) => box.current && !box.current.contains(e.target as Node) && setOpen(false);
    const esc = (e: KeyboardEvent) => e.key === "Escape" && setOpen(false);
    window.addEventListener("mousedown", away);
    window.addEventListener("keydown", esc);
    return () => {
      window.removeEventListener("mousedown", away);
      window.removeEventListener("keydown", esc);
    };
  }, [open, root]);

  const pick = (c: NewTabChoice) => {
    setOpen(false);
    onPick(c);
  };
  const chat = (s: ChatStart) => pick({ kind: "chat", agent: s.spec, effort: s.effort || undefined, prompt: s.prompt || undefined });
  const terminal = (agent: { id: string }) => root && pick({ kind: "terminal", agent: agent.id });
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (webURL(q)) pick({ kind: "browser", url: webURL(q) });
  };
  // A URL goes to the form; anything else moves in or acts on the agents.
  const onKey = (e: ReactKeyboardEvent<HTMLInputElement>) => {
    if (e.key === "Enter" && webURL(q)) return;
    const action = picker.key(e);
    const s = action === "chat" ? picker.start() : null;
    if (s) chat(s);
    else if (action === "terminal" && picker.agent?.terminal) terminal(picker.agent);
  };
  // The submenu opens on the side with room for it.
  const side = at.left + 288 + 272 < window.innerWidth ? "right" : "left";

  return (
    <div ref={box} className="relative shrink-0 self-center" style={{ ["--wails-draggable" as string]: "no-drag" }}>
      <button type="button" aria-label={t("shell.newtab.title")} title={t("shell.newtab.title")} onClick={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setAt({ top: r.bottom + 4, left: Math.min(r.left, window.innerWidth - 296) });
          setOpen((o) => !o);
        }} className="flex size-6 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
        <Plus className="size-3.5" />
      </button>
      {open && (
        <div style={{ top: at.top, left: at.left }} className="fixed z-50 w-72 rounded-lg border border-line-strong bg-sidebar p-1 shadow-xl shadow-black/50">
          <form onSubmit={submit}>
            <input
              autoFocus
              value={q}
              onChange={(e) => setQ(e.target.value)}
              onKeyDown={onKey}
              placeholder={t("shell.newtab.search")}
              aria-label={t("shell.newtab.search")}
              className="w-full rounded bg-transparent px-2 py-1.5 text-[13px] outline-none placeholder:text-muted-fg"
            />
          </form>
          <div className="my-1 flex gap-1 border-y border-line px-1 py-1">
            <button type="button" title={t("shell.newtab.terminal")} aria-label={t("shell.newtab.terminal")} disabled={!root} onClick={() => pick({ kind: "terminal" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg disabled:opacity-40">
              <SquareTerminal className="size-4" />
            </button>
            <button type="button" title={t("shell.newtab.browser")} aria-label={t("shell.newtab.browser")} onClick={() => pick({ kind: "browser", url: webURL(q) })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <Globe className="size-4" />
            </button>
            <button type="button" title={t("shell.tab.new_conversation")} aria-label={t("shell.tab.new_conversation")} onClick={() => pick({ kind: "chat" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <MessageSquarePlus className="size-4" />
            </button>
            <button type="button" title={t("shell.tab.skills")} aria-label={t("shell.tab.skills")} onClick={() => pick({ kind: "skills" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <Puzzle className="size-4" />
            </button>
            <button type="button" title={t("shell.newtab.vault")} aria-label={t("shell.newtab.vault")} onClick={() => pick({ kind: "vault" })} className="flex size-7 items-center justify-center rounded text-muted-fg hover:bg-white/10 hover:text-fg">
              <Network className="size-4" />
            </button>
          </div>
          <AgentMenu
            p={picker}
            defaultSpec={defaultAgent}
            root={root}
            error={agentsError}
            withPrompt
            side={side}
            onChat={chat}
            onTerminal={terminal}
            onManage={() => (setOpen(false), window.dispatchEvent(new Event(OPEN_AGENT_SETTINGS_EVENT)))}
          />
        </div>
      )}
    </div>
  );
}
