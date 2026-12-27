// The optional judge (ARCH 009): every call the app makes about it, to the
// window (desktop/judge.go) and to a project's dashboard, and their types.

import { projectBase, type ProjectRef } from "./api";
import { postJSON } from "./taskApi";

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
  /** The folder is on a server, where `commands` set it up; nothing is set here. */
  server: boolean;
  commands: string[];
  folder: string;
  origin: string;
  /** The project's config: "" is off. */
  destination: string;
  /** The model it asks, the destination's default filled in; "" when off. */
  model: string;
  /** The configured destination, model and address are approved. */
  approved: boolean;
  /** By destination: a key is saved. Never the key. */
  keys: Record<string, boolean>;
  destinations: DestinationInfo[];
};

export type JudgeAnswer = "yes" | "no" | "unsure" | "not_seen";

export type TestResult = {
  answers: { text: string; answer: JudgeAnswer; confidence?: number }[];
  /** One of orch's fixed words for no answer; "" when it answered. */
  failure: string;
};

export interface JudgeWindow {
  /** Writes and sends nothing. */
  read(root: string): Promise<JudgeState>;
  /** The key goes in and never comes back. */
  setKey(root: string, destination: string, key: string): Promise<JudgeState>;
  removeKey(root: string, destination: string): Promise<JudgeState>;
  /** Changing it drops that destination's key and approvals. */
  setAddress(root: string, destination: string, address: string): Promise<JudgeState>;
  /** Refused, with changed true, when `shown` is no longer what is configured. */
  approve(root: string, shown: Shown): Promise<{ state: JudgeState; changed: boolean }>;
  revoke(root: string): Promise<JudgeState>;
  /** Asks a built-in example; sends nothing of the project. */
  test(root: string, destination: string, model: string): Promise<TestResult>;
}

const unbound = () => Promise.reject(new Error("this build cannot set up the judge yet"));

/** The window's side. T1 puts the bindings here. */
export const judgeWindow: JudgeWindow = {
  read: unbound,
  setKey: unbound,
  removeKey: unbound,
  setAddress: unbound,
  approve: unbound,
  revoke: unbound,
  test: unbound,
};

/** GET /api/judge, as far as Settings reads it. */
export type JudgeStatus = {
  configured: { destination: string; model: string; url: string; approved: boolean; key_set: boolean };
  agreement: { compared: number; agreed: number; problems: number; warned: number; min: number };
};

/** Null: the project's orch is older than the judge. */
export async function readStatus(project: ProjectRef): Promise<JudgeStatus | null> {
  const res = await fetch(`${projectBase(project)}/api/judge`);
  if (res.status === 404) return null;
  if (!res.ok) throw new Error(`${res.status} ${await res.text()}`.trim());
  return (await res.json()) as JudgeStatus;
}

/** Whether the project runs verify, which the judge runs in; null when it cannot be read. */
export async function readVerifyOn(project: ProjectRef): Promise<boolean | null> {
  try {
    const res = await fetch(`${projectBase(project)}/api/config/effective`);
    if (!res.ok) return null;
    const data = (await res.json()) as { sections?: { entries: { key: string; value: string }[] }[] | null };
    const found = data.sections?.flatMap((s) => s.entries).find((e) => e.key === "verify.enabled");
    return found ? found.value === "true" : null;
  } catch {
    return null;
  }
}

/** Saves the choice in the project's config (config.Set). It approves nothing. */
export async function saveChoice(project: ProjectRef, destination: string, model: string): Promise<void> {
  await postJSON(`${projectBase(project)}/api/config`, { set: { "verify.judge.destination": destination, "verify.judge.model": model } }, "PATCH");
}
