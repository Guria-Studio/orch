import { causeOf, type CodeParams } from "./coded";

// Trust for the commands a project runs (desktop/runtrust.go). A project's own
// files name commands `orch run` executes; the host that would start the run
// refuses with run.untrusted_commands {folder, hash, commands} until the person
// allows exactly that list for that folder. withRunTrust wraps a start
// (Projects.StartRun): on that refusal it asks (shell/RunTrustPrompt.tsx),
// allows the list by its hash and starts again. A "no" rethrows the refusal,
// whose translated text says that nothing was started.

/** A command a run executes, by the config key that names it. */
export type RunCommand = { key: string; command: string };

/** What the question shows: the project's folder as the page names it, and every command. hash stands for exactly that list. */
export type RunTrustAsk = { folder: string; hash: string; commands: RunCommand[] };

/** The entry with no command of its own: the checks orch detects in each task's copy of the repository. */
export const DETECTED = "verify.detected";

/**
 * The question in a run.untrusted_commands refusal, or null when it is not all
 * there: a list that is not one, is empty, or has an entry with no key or no
 * command (DETECTED aside) cannot be shown whole, so it is not asked about.
 */
export function decodeRunAsk(params: CodeParams): RunTrustAsk | null {
  const { folder, hash, commands: json } = params ?? {};
  if (!folder || !hash || !json) return null;
  let list: unknown;
  try {
    list = JSON.parse(json);
  } catch {
    return null;
  }
  if (!Array.isArray(list) || !list.length) return null;
  const commands: RunCommand[] = [];
  for (const entry of list as unknown[]) {
    const { key, command } = (entry ?? {}) as { key?: unknown; command?: unknown };
    if (typeof key !== "string" || typeof command !== "string" || !key || (!command && key !== DETECTED)) return null;
    commands.push({ key, command });
  }
  return { folder, hash, commands };
}

type Deps = { ask: (q: RunTrustAsk) => Promise<boolean>; trust: (hash: string) => Promise<void> };

// Commands that change again between each answer and the start are asked about
// at most this many times in one start.
const MAX_ASKS = 3;

/** start, asking to allow the project's own commands when its host refuses them as not allowed yet. */
export async function withRunTrust<T>(start: () => Promise<T>, { ask, trust }: Deps): Promise<T> {
  for (let asked = 0; ; asked++) {
    try {
      return await start();
    } catch (err) {
      const c = causeOf(err);
      const q = c?.code === "run.untrusted_commands" && asked < MAX_ASKS ? decodeRunAsk(c.params) : null;
      if (!q || !(await ask(q))) throw err;
      await trust(q.hash);
    }
  }
}
