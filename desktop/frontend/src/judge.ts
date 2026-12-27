// The optional judge (ARCH 009): every call the app makes about it, to the
// window (desktop/judge.go) and to a project's dashboard, and their types.

import { Judge, type JudgeState as BoundState } from "../bindings/github.com/Guria-Studio/orch/desktop";
import { projectBase, type ProjectRef } from "./api";

/** A model offered under the model field; `price` only where one is known. */
export type Suggestion = { id: string; price?: "jev" | "free" };

/** One place the judge can be used, as the engine describes it. */
export type DestinationInfo = {
  /** "openrouter" | "typesafe" | "own" | "9router" */
  id: string;
  /** The first is the default. */
  models: Suggestion[];
  keyRequired: boolean;
  /** Where it is sent: fixed, or the saved (else default) one when editable. */
  address: string;
  editable: boolean;
};

/** What an approval holds for. The window gives it back as it showed it. */
export type Shown = { folder: string; origin: string; destination: string; model: string; address: string };

export type JudgeState = {
  /** The folder is on a server: every field is the server's, and writes go to it. */
  server: boolean;
  /** Its orch can be set up from here; an older one only with commands run there. */
  supported: boolean;
  folder: string;
  origin: string;
  /** The person's choice, else the project's suggestion (`suggested`), else "". */
  destination: string;
  model: string;
  on: boolean;
  suggested: boolean;
  /** This destination, model and address are approved. */
  approved: boolean;
  /** By destination: a key is saved. Never the key. */
  keys: Record<string, boolean>;
  destinations: DestinationInfo[];
};

export type JudgeAnswer = "yes" | "no" | "unsure" | "not_seen";

export type TestResult = {
  /** p is the probability of yes. */
  answers: { id?: string; text: string; answer: JudgeAnswer; p?: number }[];
  /** One of orch's fixed words for no answer; "" when it answered. */
  failure: string;
};

// Go writes an empty list or map as null. The rest is the binding's own, so a
// field it stops sending fails the typecheck here.
const stateOf = (b: BoundState): JudgeState => ({
  ...b,
  keys: (b.keys ?? {}) as JudgeState["keys"],
  destinations: (b.destinations ?? []).map((d) => ({ ...d, models: (d.models ?? []) as Suggestion[] })),
});

/** The window's side (desktop/judge.go). Every write is the person's own, on this Mac or on the folder's server. */
export const judgeWindow = {
  /** Writes and sends nothing. */
  read: async (root: string) => stateOf(await Judge.Read(root)),
  /** What to run on the server of a folder that is on one. */
  commands: async (root: string, destination: string, model: string, address: string): Promise<string[]> => (await Judge.Commands(root, destination, model, address)) ?? [],
  /** Another destination or model leaves it off. */
  choose: async (root: string, destination: string, model: string) => stateOf(await Judge.Choose(root, destination, model)),
  /** Off keeps the choice, the key and the approval. */
  setOn: async (root: string, on: boolean) => stateOf(await Judge.SetOn(root, on)),
  /** Approves and turns on; changed, and nothing written, when `shown` is no longer there. */
  approve: async (root: string, shown: Shown) => {
    const answer = await Judge.Approve(root, shown);
    return { state: stateOf(answer.state), changed: answer.changed };
  },
  /** Removes this project's approval; turning it on asks again. */
  revoke: async (root: string) => stateOf(await Judge.Revoke(root)),
  /** The key goes in and never comes back. `address` is the one shown: refused when another is there now. */
  setKey: async (root: string, destination: string, key: string, address: string) => stateOf(await Judge.SetKey(root, destination, key, address)),
  removeKey: async (root: string, destination: string) => stateOf(await Judge.RemoveKey(root, destination)),
  /** A different address drops that destination's key and approvals. */
  setAddress: async (root: string, destination: string, address: string) => stateOf(await Judge.SetAddress(root, destination, address)),
  /** Asks a built-in example at the address shown; sends nothing of the project. */
  test: async (root: string, destination: string, model: string, address: string): Promise<TestResult> => {
    const result = await Judge.Test(root, destination, model, address);
    return { answers: (result.answers ?? []) as TestResult["answers"], failure: result.failure };
  },
};

/** GET /api/judge, as far as Settings reads it. */
export type JudgeStatus = {
  configured: { destination: string; model: string; url: string; on: boolean; approved: boolean; key_set: boolean };
  /** By task id, the latest opinion's call. */
  tasks: Record<string, { concern: boolean; attempt: number; reasons?: string[] }>;
  agreement: { compared: number; agreed: number; problems: number; warned: number; min: number; warnings: number; block_offer: boolean };
};

/** Null: the project's orch is older than the judge. */
export async function readStatus(project: ProjectRef): Promise<JudgeStatus | null> {
  const res = await fetch(`${projectBase(project)}/api/judge`);
  if (res.status === 404) return null;
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`.trim());
  return (await res.json()) as JudgeStatus;
}

/** What the judge needs of the project: verify, which it runs in, and a worktree per task, without which orch verifies nothing. null when it cannot be read. */
export type RunConditions = { verify: boolean | null; worktree: boolean | null };

export async function readRunConditions(project: ProjectRef): Promise<RunConditions> {
  const unknown = { verify: null, worktree: null };
  try {
    const res = await fetch(`${projectBase(project)}/api/config/effective`);
    if (!res.ok) return unknown;
    const data = (await res.json()) as { sections?: { entries: { key: string; value: string }[] }[] | null };
    const entries = data.sections?.flatMap((s) => s.entries) ?? [];
    const on = (key: string) => {
      const found = entries.find((e) => e.key === key);
      return found ? found.value === "true" : null;
    };
    return { verify: on("verify.enabled"), worktree: on("dispatch.worktree_mode") };
  } catch {
    return unknown;
  }
}
