import { ChatService } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { causeOf } from "./coded";

// Workspace trust for a folder's own agent command (desktop/agenttrust.go). A
// project's config.yaml can make acp.agents.<id> any program; the Go side
// refuses to start it with agent.untrusted_command {agent, command, folder}
// until the person allows that exact command for that folder. withAgentTrust
// wraps a start (ChatService.Open, Resume): on that refusal it asks, through
// the one prompt of the window (shell/AgentTrustPrompt.tsx), allows the
// command with ChatService.TrustAgentCommand and starts again. A "no" rethrows
// the refusal, whose translated text says what was not run.

/**
 * What the prompt shows: the folder, the agent id and the command as the Go
 * side quoted it (anything that does not print already escaped there); the
 * files in the folder the command runs, each quoted the same way; and the
 * name of orch's own agent this folder's id replaces, if any.
 */
export type TrustAsk = { folder: string; agent: string; command: string; files?: string[]; shadows?: string };

/**
 * s for display: each character that does not print (controls, newlines,
 * zero-width and bidi formatting characters such as U+202E, variation
 * selectors and the others Unicode has programs ignore, the empty Braille
 * pattern, spaces other than U+0020, private-use, lone surrogates,
 * unassigned) written as an escape, the way desktop/agenttrust.go writes a
 * command: \n, \x1b, \u202e.
 * A folder's name or an agent id cannot hide or reorder what the prompt says.
 */
export function visible(s: string): string {
  return s.replace(/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}\p{Co}\p{Cs}\p{Cn}\p{Default_Ignorable_Code_Point}\u2800]|[^\S ]/gu, (c) => {
    if (c === "\n") return "\\n";
    if (c === "\t") return "\\t";
    if (c === "\r") return "\\r";
    const cp = c.codePointAt(0) ?? 0;
    if (cp < 0x80) return "\\x" + cp.toString(16).padStart(2, "0");
    if (cp <= 0xffff) return "\\u" + cp.toString(16).padStart(4, "0");
    return "\\U" + cp.toString(16).padStart(8, "0");
  });
}

export type TrustStore = {
  /** Shows q; resolves with the person's answer. A newer question answers the older one no, and so does no window. */
  ask: (q: TrustAsk) => Promise<boolean>;
  answer: (allow: boolean) => void;
  /**
   * The prompt is on screen until the returned function is called. After that
   * (the window crashed) every answer is no until another prompt is: the start
   * that asks is the old window's, and its agent would show in none.
   */
  mounted: () => () => void;
  snapshot: () => TrustAsk | null;
  subscribe: (listener: () => void) => () => void;
};

export function createTrustStore(): TrustStore {
  let current: (TrustAsk & { resolve: (allow: boolean) => void }) | null = null;
  const listeners = new Set<() => void>();
  const changed = () => listeners.forEach((l) => l());
  let shown: TrustAsk | null = null;
  let gone = false; // not before the first prompt: that one shows what was asked by then
  const answer = (allow: boolean) => {
    const c = current;
    current = null;
    shown = null;
    changed();
    c?.resolve(allow);
  };
  return {
    ask(q) {
      if (gone) return Promise.resolve(false);
      current?.resolve(false);
      return new Promise<boolean>((resolve) => {
        current = { ...q, resolve };
        shown = { folder: q.folder, agent: q.agent, command: q.command, files: q.files, shadows: q.shadows };
        changed();
      });
    },
    answer,
    mounted() {
      gone = false;
      return () => {
        gone = true;
        answer(false);
      };
    },
    snapshot: () => shown,
    subscribe(listener) {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
  };
}

/** The window's one prompt. */
export const trustPrompt = createTrustStore();

type Deps = { ask: (q: TrustAsk) => Promise<boolean>; trust: (folder: string, agent: string, command: string) => Promise<void> };

const defaultDeps: Deps = { ask: (q) => trustPrompt.ask(q), trust: (f, a, c) => ChatService.TrustAgentCommand(f, a, c) };

// A command that changes again between each answer and the start is asked
// about at most this many times in one start.
const MAX_ASKS = 3;

/** start, asking to allow a folder's own agent command when the Go side refuses it as not allowed yet. */
export async function withAgentTrust<T>(start: () => Promise<T>, deps: Deps = defaultDeps): Promise<T> {
  for (let asked = 0; ; asked++) {
    try {
      return await start();
    } catch (err) {
      const c = causeOf(err);
      if (c?.code !== "agent.untrusted_command" || asked >= MAX_ASKS) throw err;
      const p = c.params ?? {};
      const q: TrustAsk = {
        folder: p.folder ?? "",
        agent: p.agent ?? "",
        command: p.command ?? "",
        files: (p.files ?? "").split("\n").filter(Boolean),
        shadows: p.shadows ?? "",
      };
      if (!q.folder || !q.agent || !q.command || !(await deps.ask(q))) throw err;
      await deps.trust(q.folder, q.agent, q.command);
    }
  }
}
