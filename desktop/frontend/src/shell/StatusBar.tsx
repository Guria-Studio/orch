import type { ProjectTasks } from "../api";
import { useT } from "../i18n";
import { PortsButton } from "./ProjectPanels";

// The bottom strip, after Orca's: one line of what is going on, and the
// active folder's local servers (Ports).
export function StatusBar({ projects, root, onOpenURL }: { projects: ProjectTasks[]; root: string; onOpenURL: (url: string) => void }) {
  const t = useT();
  const sum = (k: "in_progress" | "blocked" | "done") => projects.reduce((n, p) => n + (p[k] || 0), 0);
  const running = sum("in_progress");
  const blocked = sum("blocked");
  return (
    <footer className="flex h-[var(--statusbar-h)] shrink-0 items-center gap-4 border-t border-line bg-card px-3 text-xs text-muted-fg">
      <span className="flex items-center gap-1.5">
        <span className={`size-1.5 rounded-full ${running ? "bg-yellow-500" : "bg-neutral-500/50"}`} />
        {t("shell.status.running", { count: running })}
      </span>
      {blocked > 0 && <span className="text-red-400">{t("shell.status.blocked", { count: blocked })}</span>}
      <span>{t("shell.status.done", { count: sum("done") })}</span>
      <span className="ml-auto" />
      {root && <PortsButton root={root} onOpenURL={onOpenURL} />}
      <span>{t("shell.status.projects", { count: projects.length })}</span>
    </footer>
  );
}
