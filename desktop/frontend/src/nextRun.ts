import { visible } from "./agentTrust";
import type { Task } from "./api";
import type { t as translate } from "./i18n";
import { isSmall } from "./taskSize";

// What is worth a look before *Start run* (shell/RunPanel.tsx): `orch run`
// starts from the todo tasks. null when none of them is small or has advice, so
// a project with neither shows nothing.
export type NextRun = { todo: number; small: number; review: Task[] };

export function nextRun(tasks: readonly Task[]): NextRun | null {
  const todo = tasks.filter((x) => x.status === "todo");
  const small = todo.filter(isSmall).length;
  const review = todo.filter((x) => (x.advice?.length ?? 0) > 0);
  return small || review.length ? { todo: todo.length, small, review } : null;
}

// The sheet *Start run* opens (shell/RunReview.tsx): what the next run would
// do, and what would stop it, off the project's dashboard API.

export type RunOptions = { small: boolean; stop_after_s: number };

/** The sheet's two controls as a run's options; hours that are no positive number set no limit. */
export function runOptions(small: boolean, hours: string): RunOptions {
  const h = Number(hours);
  return { small, stop_after_s: h > 0 && Number.isFinite(h) ? Math.round(h * 3600) : 0 };
}

/** One row of /api/preflight (internal/preflight.Problem). */
export type Problem = { code: string; route: string; detail: string; commands?: string[] };

const COMMANDS = {
  claude_commands_missing: "runfeed.pre.claude_missing",
  claude_commands_manual: "runfeed.pre.claude_manual",
  claude_commands_refused: "runfeed.pre.claude_refused",
} as const;

/** problems without the missing commands the permissions card is about to ask for (rules), so that they are not said twice. */
export function notAsked(problems: readonly Problem[], rules: readonly string[]): Problem[] {
  return problems.flatMap((p) => {
    if (p.code !== "claude_commands_missing" || !p.commands) return [p];
    const commands = p.commands.filter((c) => !rules.includes(`Bash(${c})`));
    return commands.length ? [{ ...p, commands }] : [];
  });
}

export function problemText({ code, route, detail, commands }: Problem, t: typeof translate): string {
  switch (code) {
    case "claude_commands_missing":
    case "claude_commands_manual":
    case "claude_commands_refused":
      return t(COMMANDS[code], { commands: (commands ?? []).map(visible).join(", ") });
    case "model_not_listed":
      return t("runfeed.pre.model", { route });
    case "program_missing":
      return t("runfeed.pre.program", { route });
    case "ocr_not_ready":
      return t("runfeed.pre.ocr");
    case "review_model_not_listed":
      // The model is only in the detail's words, "… does not list <model>".
      return t("runfeed.pre.review_model", { model: /does not list (\S+)/.exec(detail)?.[1] ?? detail });
    case "base_dirty":
      return t("runfeed.pre.dirty");
    default:
      return detail || code; // a newer orch's
  }
}

export type ReviewEstimate = { tasks: string[]; cost_usd: number; wall_s: number; confidence: string };
export type ReviewQuota = { backend: string; windows: { window: string; utilization: number }[] | null };
export type Review = {
  estimate: ReviewEstimate | null;
  problems: Problem[];
  quota: ReviewQuota[];
  /** Why a read failed, "" when none did; a path an older orch lacks is no failure. */
  error: string;
};

export async function readReview(base: string, small: boolean, get: (url: string) => Promise<Response> = (url) => fetch(url)): Promise<Review> {
  let error = "";
  const read = async <T,>(path: string): Promise<T | null> => {
    try {
      const res = await get(base + path);
      if (res.ok) return (await res.json()) as T;
      if (res.status !== 404) error ||= `HTTP ${res.status}`;
    } catch (e) {
      error ||= String((e as Error).message ?? e);
    }
    return null;
  };
  const only = small ? "?only_small=true" : "";
  const [estimate, problems, quota] = await Promise.all([
    read<ReviewEstimate>(`/api/estimate${only}`),
    read<Problem[]>(`/api/preflight${only}`),
    read<{ providers?: ReviewQuota[] }>("/api/quota"),
  ]);
  return { estimate, problems: problems ?? [], quota: quota?.providers ?? [], error };
}
