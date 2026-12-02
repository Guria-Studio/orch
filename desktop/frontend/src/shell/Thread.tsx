import { useEffect, useLayoutEffect, useRef, useState, type KeyboardEvent } from "react";
import { ArrowUp, Brain, Check, ChevronRight, Circle, LoaderCircle, Square, X } from "lucide-react";
import { ChatService } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Workspace } from "../api";
import type { Conversation, Item, ToolBody } from "../chat";
import { hunks, lineDiff } from "../diff";
import { Markdown } from "./Code";

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// A conversation with an agent, after T3 Code: the thread, then the composer.
export function Thread({ conversation, onSend, onCancel, onOpenFile }: { conversation: Conversation; onSend: (text: string) => Promise<void>; onCancel: () => void; onOpenFile: (path: string) => void }) {
  const end = useRef<HTMLDivElement>(null);
  useLayoutEffect(() => end.current?.scrollIntoView({ block: "end" }), [conversation.items]);
  return (
    <div className="flex h-full flex-col">
      <div className="min-h-0 flex-1 overflow-y-auto">
        <div className="mx-auto flex max-w-3xl flex-col gap-4 px-6 py-6 select-text">
          {conversation.items.map((item, i) => (
            <ItemView key={i} item={item} conversation={conversation} onOpenFile={onOpenFile} />
          ))}
          {conversation.busy && <Working />}
          <div ref={end} />
        </div>
      </div>
      <Composer conversation={conversation} busy={conversation.busy} onSend={onSend} onCancel={onCancel} />
    </div>
  );
}

function Working() {
  return (
    <div className="flex items-center gap-2 text-xs text-muted-fg">
      <LoaderCircle className="size-3.5 animate-spin" /> Working…
    </div>
  );
}

function ItemView({ item, conversation, onOpenFile }: { item: Item; conversation: Conversation; onOpenFile: (path: string) => void }) {
  switch (item.kind) {
    case "user":
      return <div className="ml-auto max-w-[85%] rounded-2xl rounded-br-md bg-muted px-4 py-2.5 text-sm whitespace-pre-wrap">{item.text}</div>;
    case "agent":
      return <Markdown text={item.text} onOpenFile={onOpenFile} />;
    case "thought":
      return (
        <details className="group text-xs text-muted-fg">
          <summary className="flex cursor-pointer list-none items-center gap-1.5 hover:text-fg">
            <Brain className="size-3.5" /> Thinking
            <ChevronRight className="size-3 transition-transform group-open:rotate-90" />
          </summary>
          <div className="mt-1.5 border-l border-line pl-3 whitespace-pre-wrap">{item.text}</div>
        </details>
      );
    case "tool":
      return <Tool title={item.title} status={item.status} body={item.body} />;
    case "permission":
      return <PermissionCard item={item} conversation={conversation} />;
    case "plan":
      return (
        <ol className="space-y-1 rounded-lg border border-line p-3 text-[13px]">
          {item.entries.map((e, i) => (
            <li key={i} className={`flex items-start gap-2 ${e.status === "completed" ? "text-muted-fg line-through" : ""}`}>
              {e.status === "completed" ? (
                <Check className="mt-0.5 size-3.5 shrink-0 text-emerald-500" />
              ) : e.status === "in_progress" ? (
                <LoaderCircle className="mt-0.5 size-3.5 shrink-0 animate-spin text-yellow-500" />
              ) : (
                <Circle className="mt-0.5 size-3.5 shrink-0 text-muted-fg" />
              )}
              {e.content}
            </li>
          ))}
        </ol>
      );
    case "note":
      return <div className="text-xs text-muted-fg">{item.text}</div>;
    case "error":
      return <div className="rounded-md border border-red-500/30 bg-red-500/10 px-3 py-2 text-xs text-red-300">{item.text}</div>;
  }
}

function Tool({ title, status, body }: { title: string; status: string; body: ToolBody[] }) {
  const icon =
    status === "completed" ? (
      <Check className="size-3.5 text-emerald-500" />
    ) : status === "failed" ? (
      <X className="size-3.5 text-red-400" />
    ) : (
      <LoaderCircle className="size-3.5 animate-spin text-muted-fg" />
    );
  return (
    <details className="group rounded-lg border border-line bg-card/60" open={body.some((b) => b.type === "diff")}>
      <summary className="flex cursor-pointer list-none items-center gap-2 px-3 py-2 text-[13px]">
        {icon}
        <span className="truncate font-medium">{title}</span>
        {body.length > 0 && <ChevronRight className="ml-auto size-3.5 text-muted-fg transition-transform group-open:rotate-90" />}
      </summary>
      {body.length > 0 && (
        <div className="space-y-2 border-t border-line p-2">
          {body.map((b, i) =>
            b.type === "diff" ? <Diff key={i} {...b} /> : <pre key={i} className="max-h-64 overflow-auto font-mono text-2xs whitespace-pre-wrap text-fg/80">{b.text}</pre>,
          )}
        </div>
      )}
    </details>
  );
}

function Diff({ path, oldText, newText }: { path: string; oldText: string; newText: string }) {
  const lines = hunks(lineDiff(oldText, newText));
  return (
    <div className="overflow-hidden rounded-md border border-line">
      <div className="truncate bg-muted/60 px-2 py-1 font-mono text-2xs text-muted-fg">{path}</div>
      <pre className="max-h-80 overflow-auto font-mono text-2xs leading-5">
        {lines.map((l, i) =>
          l === null ? (
            <div key={i} className="px-2 text-muted-fg/60">⋯</div>
          ) : (
            <div key={i} className={`px-2 ${l.op === "+" ? "bg-emerald-500/10 text-emerald-300" : l.op === "-" ? "bg-red-500/10 text-red-300" : "text-fg/60"}`}>
              {l.op} {l.text}
            </div>
          ),
        )}
      </pre>
    </div>
  );
}

function PermissionCard({ item, conversation }: { item: Extract<Item, { kind: "permission" }>; conversation: Conversation }) {
  const [error, setError] = useState("");
  const style = (kind: string) =>
    kind.startsWith("allow") ? "border-emerald-500/40 text-emerald-300 hover:bg-emerald-500/10" : "border-red-500/40 text-red-300 hover:bg-red-500/10";
  return (
    <div className={`rounded-lg border p-3 ${item.done ? "border-line opacity-60" : "border-accent/50 bg-accent/5"}`}>
      <div className="mb-2 text-[13px] font-medium">{item.title}</div>
      <div className="flex flex-wrap gap-2">
        {item.options.map((o) => (
          <button
            key={o.optionId}
            type="button"
            disabled={item.done}
            title={o.kind === "allow_always" ? "The agent remembers this; orch does not keep it" : undefined}
            onClick={() => ChatService.Answer(conversation.id, item.id, o.optionId).catch((e) => setError(errorText(e)))}
            className={`rounded-md border px-3 py-1 text-xs font-medium disabled:cursor-default ${style(o.kind)} ${item.choice === o.optionId ? "ring-1 ring-current" : ""}`}
          >
            {o.name}
          </button>
        ))}
        {item.done && !item.choice && <span className="self-center text-2xs text-muted-fg">cancelled</span>}
      </div>
      {error && <div className="mt-2 text-2xs text-red-400">{error}</div>}
    </div>
  );
}

// The composer: Enter sends, Shift+Enter is a new line; Stop while a turn runs.
export function Composer({
  conversation,
  busy,
  onSend,
  onCancel,
  header,
  disabled,
}: {
  conversation?: Conversation;
  busy: boolean;
  onSend: (text: string) => Promise<void>;
  onCancel?: () => void;
  header?: React.ReactNode;
  disabled?: boolean;
}) {
  const [text, setText] = useState("");
  const [error, setError] = useState("");
  const box = useRef<HTMLTextAreaElement>(null);
  useEffect(() => box.current?.focus(), [conversation?.id]);
  useLayoutEffect(() => {
    const el = box.current;
    if (!el) return;
    el.style.height = "auto";
    el.style.height = `${Math.min(el.scrollHeight, 240)}px`;
  }, [text]);

  const send = async () => {
    const t = text.trim();
    if (!t || busy || disabled) return;
    setText("");
    setError("");
    try {
      await onSend(t);
    } catch (err) {
      setText(t);
      setError(errorText(err));
    }
  };
  const onKey = (e: KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.key === "Enter" && !e.shiftKey && !e.nativeEvent.isComposing) {
      e.preventDefault();
      void send();
    }
  };
  const model = conversation?.options.find((o) => o.category === "model");

  return (
    <div className="mx-auto w-full max-w-3xl px-6 pb-5">
      {error && <div className="mb-2 text-xs text-red-400 select-text">{error}</div>}
      <div className="rounded-2xl border border-line-strong bg-card shadow-lg shadow-black/30 focus-within:border-accent/60">
        {header}
        <textarea
          ref={box}
          rows={1}
          value={text}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={onKey}
          placeholder={conversation ? "Ask for follow-up changes" : "Ask the agent to do something in this project"}
          className="block max-h-60 w-full resize-none bg-transparent px-4 pt-3 pb-1 text-sm outline-none placeholder:text-muted-fg/60"
        />
        <div className="flex items-center gap-2 px-3 pb-2.5">
          {conversation && <span className="truncate text-2xs text-muted-fg">{conversation.agent}</span>}
          {conversation && model && (model.options?.length ?? 0) > 0 && (
            <select
              aria-label="Model"
              defaultValue={String(model.currentValue ?? "")}
              onChange={(e) => ChatService.SetOption(conversation.id, "model", e.target.value).catch((err) => setError(errorText(err)))}
              className="max-w-48 truncate rounded-md bg-transparent py-0.5 font-mono text-2xs text-muted-fg outline-none hover:text-fg"
            >
              {model.options!.map((o) => (
                <option key={o.value} value={o.value}>
                  {o.name || o.value}
                </option>
              ))}
            </select>
          )}
          {conversation?.cost && <span className="text-2xs text-muted-fg/70 tabular-nums">{conversation.cost}</span>}
          <span className="ml-auto" />
          {busy ? (
            <button type="button" aria-label="Stop" title="Stop the turn" onClick={onCancel} className="flex size-7 items-center justify-center rounded-full bg-fg text-bg hover:bg-fg/80">
              <Square className="size-3 fill-current" />
            </button>
          ) : (
            <button
              type="button"
              aria-label="Send"
              title="Send (Enter)"
              disabled={!text.trim() || disabled}
              onClick={() => void send()}
              className="flex size-7 items-center justify-center rounded-full bg-accent text-white hover:bg-accent/90 disabled:bg-muted disabled:text-muted-fg"
            >
              <ArrowUp className="size-4" />
            </button>
          )}
        </div>
      </div>
    </div>
  );
}

// A conversation not started yet: pick the project and the agent, write the
// first message; sending starts the agent and sends it.
export function NewThread({ workspaces, root, agent: picked, onRoot, onStart }: { workspaces: Workspace[]; root: string; agent?: string; onRoot: (root: string) => void; onStart: (agent: string, text: string) => Promise<void> }) {
  const project = workspaces.find((w) => w.root === root);
  const [agents, setAgents] = useState<string[]>([]);
  const [agent, setAgent] = useState(() => picked || localStorageGet("orch.agent") || "claude-acp");
  useEffect(() => void (picked && setAgent(picked)), [picked]);
  const [busy, setBusy] = useState(false);
  useEffect(() => {
    if (!project) return;
    void ChatService.Agents(project.root).then((ids) => setAgents(ids ?? []), () => setAgents([]));
  }, [project?.root]);

  const header = (
    <div className="flex flex-wrap items-center gap-2 border-b border-line px-3 py-2 text-2xs text-muted-fg">
      <select aria-label="Folder" value={root} onChange={(e) => onRoot(e.target.value)} className="max-w-56 truncate rounded-md bg-muted/70 px-2 py-1 text-fg outline-none">
        {workspaces.map((w) => (
          <option key={w.root} value={w.root}>
            {w.name}
          </option>
        ))}
      </select>
      <input
        aria-label="Agent"
        list="orch-agents"
        value={agent}
        onChange={(e) => setAgent(e.target.value)}
        placeholder="agent[/model]"
        className="w-56 rounded-md bg-muted/70 px-2 py-1 font-mono text-fg outline-none"
      />
      <datalist id="orch-agents">
        {agents.map((id) => (
          <option key={id} value={id} />
        ))}
      </datalist>
      {busy && (
        <span className="flex items-center gap-1">
          <LoaderCircle className="size-3 animate-spin" /> starting {agent}…
        </span>
      )}
    </div>
  );

  return (
    <div className="flex h-full flex-col justify-end">
      <div className="mx-auto mb-6 max-w-3xl px-6 text-center">
        <h2 className="text-2xl font-semibold tracking-tight">What should the agent do?</h2>
        <p className="mt-1 text-sm text-muted-fg">It works in {project ? <span className="font-mono">{project.root}</span> : "the project"}, and asks before it acts.</p>
      </div>
      <Composer
        busy={busy}
        disabled={!project || !agent.trim()}
        header={header}
        onSend={async (text) => {
          setBusy(true);
          try {
            localStorageSet("orch.agent", agent.trim());
            await onStart(agent.trim(), text);
          } finally {
            setBusy(false);
          }
        }}
      />
    </div>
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
