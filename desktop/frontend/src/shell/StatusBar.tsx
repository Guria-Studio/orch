import type { ProjectTasks } from "../api";
import { hostLabel, hostOf } from "../hosts";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { PortsButton } from "./ProjectPanels";
import { UpdateNotice } from "./UpdateNotice";

// The bottom strip, after Orca's: one line of what is going on, a newer
// app's notice (UpdateNotice), and the active folder's local servers (Ports). Ports read this Mac's sockets, so a
// folder on a server gets, in their place, the name of its server and what
// runs there.
export function StatusBar({ projects, root, servers = [], onOpenURL }: { projects: ProjectTasks[]; root: string; servers?: readonly ServerInfo[]; onOpenURL: (url: string) => void }) {
  const t = useT();
  const host = root ? hostOf(root) : "local";
  const server = host === "local" ? "" : hostLabel(host, servers);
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
      <UpdateNotice />
      {server ? (
        <span title={t("remote.status.on_server_hint", { server })}>{t("remote.status.on_server", { server })}</span>
      ) : (
        root && <PortsButton root={root} onOpenURL={onOpenURL} />
      )}
      <span>{t("shell.status.projects", { count: projects.length })}</span>
    </footer>
  );
}
