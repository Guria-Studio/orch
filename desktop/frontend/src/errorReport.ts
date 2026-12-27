// The window's own errors, told to Go (Telemetry.WindowError), which checks
// everything again and decides whether anything leaves. Only the kind and the
// places in the app's own scripts go: never a message, a URL or a name, which
// can hold the person's text.
import { Telemetry } from "../bindings/github.com/Guria-Studio/orch/desktop";

type Where = "error" | "rejection" | "render";

const kinds: Record<string, string> = {
  TypeError: "type",
  ReferenceError: "reference",
  RangeError: "range",
  SyntaxError: "syntax",
};

// Not faults of the window: work that was cancelled (Monaco's "Canceled",
// Wails' two), and a Go method answering with an error, which is most often the
// person's own situation.
const noise = new Set(["Canceled", "CancelError", "CancelledRejectionError", "RuntimeError"]);

// What keeps a loop in the window from calling Go without end.
const perMinute = 5;
let since = 0;
let count = 0;
let busy = false;

function positions(stack: string) {
  return [...stack.matchAll(/(assets\/[A-Za-z0-9_.-]+\.js):(\d+):(\d+)/g)]
    .slice(0, 50)
    .map(([, file, line, col]) => ({ file, line: Number(line), col: Number(col) }));
}

function send(where: Where, thrown: unknown, script = "") {
  // busy: a failure in here must not report itself.
  if (busy) return;
  busy = true;
  try {
    const e = thrown instanceof Error ? thrown : undefined;
    // The browser's own notice that a resize was handled a frame late.
    if ((e && noise.has(e.name)) || e?.message.startsWith("ResizeObserver loop")) return;
    // The message is taken out first: a stack may repeat it, and it is text.
    let stack = e?.stack ?? "";
    if (e?.message) stack = stack.split(e.message).join("");
    const at = positions(stack || script);
    if (at.length === 0) return;
    const now = Date.now();
    if (now - since >= 60_000) [since, count] = [now, 0];
    if (++count > perMinute) return;
    const kind = where === "error" ? (kinds[e?.name ?? ""] ?? "error") : where;
    void Promise.resolve(Telemetry.WindowError(kind, at)).catch(() => {});
  } catch {
    // Reporting is not worth an error.
  } finally {
    busy = false;
  }
}

export function reportWindowError(where: Where, thrown: unknown): void {
  send(where, thrown);
}

export function installErrorReports(): void {
  window.addEventListener("error", (event) => send("error", event.error, `${event.filename}:${event.lineno}:${event.colno}`));
  window.addEventListener("unhandledrejection", (event) => send("rejection", event.reason));
}
