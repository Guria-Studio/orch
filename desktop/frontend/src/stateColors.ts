// One colour per state, on every screen (the owner's decision: running is
// yellow, as on the board): a task's status, the same words for the run that
// works on it, and waiting on CI. A connected server is not here: it is not a
// task's state. Classes are written whole, so Tailwind finds them.
export const STATE = {
  "in-progress": { dot: "bg-yellow-500", text: "text-yellow-400", border: "border-yellow-500", spin: "border-t-yellow-400 motion-reduce:border-yellow-400/70", hex: "var(--color-yellow-500)" },
  done: { dot: "bg-emerald-500", text: "text-emerald-400", border: "border-emerald-500/70", hex: "var(--color-emerald-500)" },
  blocked: { dot: "bg-red-500", text: "text-red-400", border: "border-red-500/80", box: "border-red-500/30 bg-red-500/10", hex: "var(--color-red-500)" },
  ci: { dot: "bg-sky-500", text: "text-sky-400", border: "border-sky-500", hex: "var(--color-sky-500)" },
  todo: { dot: "bg-neutral-500", border: "border-line-strong", hex: "var(--color-neutral-500)" },
  backlog: { dot: "border border-neutral-500", border: "border-line", hex: "var(--color-neutral-600)" },
} as const;
