import { useEffect, useSyncExternalStore } from "react";
import { Telemetry } from "../bindings/github.com/Guria-Studio/orch/desktop";
import type { TelemetrySetting } from "./models";
import { toastError } from "./toasts";

// The window's side of the error reports' setting (telemetry.go): one copy
// for the notice card and Settings. The Go side reads the files `orch
// telemetry` writes, so it is read again whenever one of them appears and when
// the window is focused, after a command in a terminal.

let setting: TelemetrySetting | null = null;
const listeners = new Set<() => void>();

function set(next: TelemetrySetting | null) {
  setting = next;
  listeners.forEach((l) => l());
}

async function refresh() {
  try {
    set((await Telemetry.Setting()) ?? null);
  } catch {
    // Nothing to show is the safe state: no card, and Settings waits.
  }
}

async function change(call: () => PromiseLike<TelemetrySetting>) {
  try {
    set(await call());
  } catch (err) {
    toastError(err);
    await refresh();
  }
}

export const telemetryStore = {
  subscribe(listener: () => void) {
    if (!listeners.size) window.addEventListener("focus", refresh);
    listeners.add(listener);
    return () => {
      listeners.delete(listener);
      if (!listeners.size) window.removeEventListener("focus", refresh);
    };
  },
  snapshot: () => setting,
  refresh,
  setOn: (on: boolean) => change(() => Telemetry.SetOn(on)),
  /** The card's "Got it" (off false) and "Turn off". */
  closeNotice: (off: boolean) => change(() => Telemetry.CloseNotice(off)),
  reset: () => change(() => Telemetry.Reset()),
  /** Forgets what was read (tests). */
  clear: () => set(null),
};

/** The setting, read again when a place that shows it appears; null until read. */
export function useTelemetry(): TelemetrySetting | null {
  useEffect(() => void refresh(), []);
  return useSyncExternalStore(telemetryStore.subscribe, telemetryStore.snapshot, telemetryStore.snapshot);
}
