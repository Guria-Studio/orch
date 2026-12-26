import { causeOf } from "./coded";
import { parseRoot } from "./hosts";
import { canAct, type CanAct, type ServersState } from "./servers";

// The run panel's state (docs/arch/002-remote-workspace.md C12, FR-36..FR-38,
// FR-33): whether a run is going (the server's word on it, or the count of
// tasks in progress when it gives none; either way also when it was started
// elsewhere), the output the "run-output" events carry, and which buttons to
// offer. The output is cleared once per new run: when this panel starts one,
// or when the server names another. Pure: no timers, no I/O; the component
// feeds events in.

/** The most output kept in the view: the last 1 MiB (the host serves at most that far back). */
export const maxViewBytes = 1 << 20;

/** The subset of the Go side's "run-output" event this module reads. */
export type RunOutputEvent = { root: string; data?: string; offset: number; gap?: number };

export type RunPart = { kind: "gap"; bytes: number } | { kind: "data"; bytes: Uint8Array };

export type RunButton = "start" | "stop" | "stopNow";

export type RunPanel = {
  root: string;
  /** Whether the run goes on: `said`, or `count` without it. */
  running: boolean;
  /** The count of tasks in progress, or what starting and stopping last answered. */
  count: boolean;
  /** /api/now's run.status is live; null when it gave none. */
  said: boolean | null;
  /** The run the server last named; unset until it names one, and after a start. */
  runId?: string;
  /** The run on screen when this panel started another: its row says nothing of the new one. */
  replaced?: string;
  /** A first stop was asked for this run; the next step is *Stop now*. */
  stopping: boolean;
  /** The log offset the next byte is expected at. */
  offset: number;
  /** What to draw, oldest first; data parts hold at most maxViewBytes in all. */
  view: RunPart[];
  /** Data bytes currently in view. */
  size: number;
};

export type RunAction =
  | { type: "dashboard"; running: boolean }
  /** /api/now's run; live is null without a run.status. */
  | { type: "server"; runId?: string; live: boolean | null }
  /** This panel started a run; replaced is the run /api/now showed then. */
  | { type: "started"; replaced?: string }
  | { type: "stop" }
  | { type: "output"; event: RunOutputEvent };

export function initRunPanel(root: string, running = false): RunPanel {
  return { root, running, count: running, said: null, stopping: false, offset: 0, view: [], size: 0 };
}

/** The buttons to offer: Start when idle, Stop run, then Stop now after a first stop. */
export function buttons(p: RunPanel): RunButton[] {
  if (!p.running) return ["start"];
  return p.stopping ? ["stopNow"] : ["stop"];
}

/** Whether a run action may go ahead now: refused with remote.offline while the server is not connected. */
export function guardRun(root: string, s: ServersState): CanAct {
  return canAct(root, s);
}

/**
 * The code a run refusal is worded by. A server's run keeps its own; a run on
 * this Mac has wordings of its own for the run codes (theirs speak of "the
 * server") and none for remote.protocol, whose text blames the server: there
 * the Go side's own sentence says what went wrong.
 */
export function runCode(code: string | null | undefined, root: string): string | undefined {
  if (!code) return undefined;
  if (parseRoot(root).host !== "local") return code;
  if (code === "run.already_running" || code === "run.not_running") return `${code}_local`;
  if (code === "remote.protocol") return undefined;
  return code;
}

/** Whether an attach failed only because no run has written a log for the project yet: nothing to show, nothing to report. */
export function noRunYet(err: unknown): boolean {
  const c = causeOf(err);
  return c?.code === "remote.protocol" && c.params?.detail === "no run log";
}

function decode(b64: string): Uint8Array {
  const bin = atob(b64);
  const out = new Uint8Array(bin.length);
  for (let i = 0; i < bin.length; i++) out[i] = bin.charCodeAt(i);
  return out;
}

/** Drops the oldest bytes until at most `max` data bytes remain. */
function trim(view: RunPart[], size: number, max: number): { view: RunPart[]; size: number } {
  let over = size - max;
  if (over <= 0) return { view, size };
  const out = view.slice();
  while (over > 0 && out.length > 0) {
    const first = out[0];
    if (first.kind === "gap") {
      out.shift();
      continue;
    }
    if (first.bytes.length <= over) {
      over -= first.bytes.length;
      out.shift();
    } else {
      out[0] = { kind: "data", bytes: first.bytes.subarray(over) };
      over = 0;
    }
  }
  return { view: out, size: max };
}

function output(p: RunPanel, e: RunOutputEvent): RunPanel {
  if (e.root !== p.root) return p;
  let view = p.view;
  let size = p.size;
  let offset = p.offset;
  if (e.gap && e.gap > 0) {
    view = [...view, { kind: "gap", bytes: e.gap }];
    offset = e.offset;
  }
  if (e.data) {
    const all = decode(e.data);
    // A re-attach replays from an earlier offset: keep only what is new.
    const skip = offset - e.offset;
    const bytes = skip > 0 ? all.subarray(Math.min(skip, all.length)) : all;
    if (bytes.length > 0) {
      view = [...view, { kind: "data", bytes }];
      size += bytes.length;
    }
    offset = Math.max(offset, e.offset + all.length);
  } else if (offset < e.offset) {
    offset = e.offset;
  }
  const t = trim(view, size, maxViewBytes);
  return { ...p, offset, view: t.view, size: t.size };
}

const noOutput = { offset: 0, view: [], size: 0 };

function server(p: RunPanel, runId: string | undefined, live: boolean | null): RunPanel {
  if (runId !== undefined && runId === p.replaced) return p;
  if (live === null) return { ...p, said: null, running: p.count };
  const another = p.runId !== undefined && runId !== p.runId;
  return { ...p, ...(another ? noOutput : {}), runId, said: live, running: live, stopping: live && !another && p.stopping };
}

export function runReducer(p: RunPanel, a: RunAction): RunPanel {
  switch (a.type) {
    case "dashboard":
      if (p.said !== null || a.running === p.running) return { ...p, count: a.running };
      // Without the server's word a run that begins to count is a new one, and
      // its output replaces the last run's.
      return { ...p, ...(a.running ? noOutput : {}), count: a.running, running: a.running, stopping: false };
    case "server":
      return server(p, a.runId, a.live);
    case "started":
      return { ...p, ...noOutput, count: true, running: true, said: null, runId: undefined, replaced: a.replaced, stopping: false };
    case "stop":
      return p.running ? { ...p, stopping: true } : p;
    case "output":
      return output(p, a.event);
  }
}

/** The view as text, a marker line where bytes were skipped; `gapText` is the copy for the marker. */
export function viewText(p: RunPanel, gapText: (bytes: number) => string): string {
  const dec = new TextDecoder();
  return p.view.map((x) => (x.kind === "gap" ? `\n${gapText(x.bytes)}\n` : dec.decode(x.bytes, { stream: true }))).join("");
}
