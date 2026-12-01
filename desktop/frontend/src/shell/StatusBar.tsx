import type { ProjectTasks } from "../api";

// The bottom strip, after Orca's: one line of what is going on.
export function StatusBar({ projects }: { projects: ProjectTasks[] }) {
  const sum = (k: "in_progress" | "blocked" | "done") => projects.reduce((n, p) => n + (p[k] || 0), 0);
  const running = sum("in_progress");
  const blocked = sum("blocked");
  return (
    <footer className="flex h-[var(--statusbar-h)] shrink-0 items-center gap-4 border-t border-line bg-card px-3 text-xs text-muted-fg">
      <span className="flex items-center gap-1.5">
        <span className={`size-1.5 rounded-full ${running ? "bg-yellow-500" : "bg-neutral-500/50"}`} />
        {running} running
      </span>
      {blocked > 0 && <span className="text-red-400">{blocked} blocked</span>}
      <span>{sum("done")} done</span>
      <span className="ml-auto">
        {projects.length} project{projects.length === 1 ? "" : "s"}
      </span>
    </footer>
  );
}
