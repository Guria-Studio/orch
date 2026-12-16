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

/** What the prompt shows: the folder, the agent id and the command as the Go side quoted it. */
export type TrustAsk = { folder: string; agent: string; command: string };

export type TrustStore = {
  /** Shows q; resolves with the person's answer. A newer question answers the older one no. */
  ask: (q: TrustAsk) => Promise<boolean>;
  answer: (allow: boolean) => void;
  snapshot: () => TrustAsk | null;
  subscribe: (listener: () => void) => () => void;
};

export function createTrustStore(): TrustStore {
  let current: (TrustAsk & { resolve: (allow: boolean) => void }) | null = null;
  const listeners = new Set<() => void>();
  const changed = () => listeners.forEach((l) => l());
  let shown: TrustAsk | null = null;
  return {
    ask(q) {
      current?.resolve(false);
      return new Promise<boolean>((resolve) => {
        current = { ...q, resolve };
        shown = { folder: q.folder, agent: q.agent, command: q.command };
        changed();
      });
    },
    answer(allow) {
      const c = current;
      current = null;
      shown = null;
      changed();
      c?.resolve(allow);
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
      const q: TrustAsk = { folder: c.params?.folder ?? "", agent: c.params?.agent ?? "", command: c.params?.command ?? "" };
      if (!q.folder || !q.agent || !q.command || !(await deps.ask(q))) throw err;
      await deps.trust(q.folder, q.agent, q.command);
    }
  }
}
