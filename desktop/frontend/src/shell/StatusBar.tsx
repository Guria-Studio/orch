import { useState } from "react";
import type { ProjectTasks } from "../api";
import { hostLabel, hostOf } from "../hosts";
import { useT } from "../i18n";
import type { ServerInfo } from "../servers";
import { usageStore, type UsageStore } from "../usageStore";
import type { Section } from "./prefs";
import { PortsButton } from "./ProjectPanels";
import { NoticesItem } from "./Toaster";
import { UpdateNotice, UpdateReady } from "./UpdateNotice";
import { AgentsItem } from "./statusbar/AgentsItem";
import { useFooterData } from "./statusbar/data";
import { BranchItem } from "./statusbar/BranchItem";
import { FitRow } from "./statusbar/FitRow";
import { QuotaItem } from "./statusbar/QuotaItem";
import { RefreshButton } from "./statusbar/RefreshButton";
import { ServerItem } from "./statusbar/ServerItem";
import { SpendItem } from "./statusbar/SpendItem";
import { TerminalsItem } from "./statusbar/TerminalsItem";
import { STATE } from "../stateColors";

// Where the footer's items take the user (App builds them).
export type FooterActions = {
  revealUsage(cli: string): void; // App: setLeftOpen(true); usageStore.reveal(cli)
  openSettings(section: Section): void; // App: setSection(section); open({ kind: "setup" })
  openServerSessions(serverId: string): void; // F16
  openTerminal(root: string): void; // F16
  showSourceControl(root: string): void; // F16
  onOpenURL(url: string): void; // the ports
};

// The bottom strip, after Orca's: one line of what is going on, the quota of
// each agent CLI, a newer app's notice (UpdateNotice; UpdateReady once it is downloaded), and the active folder's
// local servers (Ports). Ports read this Mac's sockets, so a folder on a
// server gets, in their place, the name of its server and what runs there.
// It reads once (useFooterData) and hands the items what they show.
export function StatusBar({
  projects,
  root,
  servers = [],
  localTerminals,
  off = [],
  actions,
  store = usageStore,
}: {
  projects: ProjectTasks[];
  root: string;
  servers?: readonly ServerInfo[];
  localTerminals: number; // F16's terminals item
  off?: readonly string[];
  actions: FooterActions;
  store?: UsageStore;
}) {
  const t = useT();
  const [refreshKey, setRefreshKey] = useState(0);
  const data = useFooterData({ root, servers, off, refreshKey, store });
  const refresh = async () => {
    setRefreshKey((k) => k + 1);
    await store.refresh();
  };
  const host = root ? hostOf(root) : "local";
  const server = host === "local" ? "" : hostLabel(host, servers);
  const sum = (k: "in_progress" | "blocked" | "done") => projects.reduce((n, p) => n + (p[k] || 0), 0);
  const running = sum("in_progress");
  const blocked = sum("blocked");
  const on = (id: string) => !off.includes(id);
  return (
    <footer className="flex h-[var(--statusbar-h)] shrink-0 items-center gap-4 border-t border-line bg-card px-3 text-xs text-muted-fg">
      <FitRow
        quotaCompact={on("quota") && <QuotaItem cards={data.cards} now={data.now} compact actions={actions} />}
        items={{
          running: on("tasks") && (
            <>
              <span className="flex items-center gap-1.5">
                <span className={`size-1.5 rounded-full ${running ? STATE["in-progress"].dot : STATE.todo.dot}`} />
                {t("shell.status.running", { count: running })}
              </span>
              {blocked > 0 && <span className="text-red-400">{t("shell.status.blocked", { count: blocked })}</span>}
            </>
          ),
          done: on("tasks") && <span>{t("shell.status.done", { count: sum("done") })}</span>,
          quota: on("quota") && <QuotaItem cards={data.cards} now={data.now} compact={false} actions={actions} />,
          agents: on("agents") && <AgentsItem agents={data.agents} actions={actions} />,
          update: <UpdateNotice />,
          server: on("server") && <ServerItem root={root} servers={servers} actions={actions} />,
          branch: on("branch") && <BranchItem branch={data.checkout} root={root} actions={actions} />,
          terminals: on("terminals") && <TerminalsItem root={root} localTerminals={localTerminals} sessions={data.sessions} actions={actions} />,
          spend: on("spend") && <SpendItem spend={data.usage.spend} actions={actions} />,
          ports: on("ports") && !server && root && <PortsButton root={root} onOpenURL={actions.onOpenURL} />,
          refresh: on("refresh") && <RefreshButton onRefresh={() => void refresh()} busy={data.usage.reading} />,
          projects: on("projects") && <span>{t("shell.status.projects", { count: projects.length })}</span>,
        }}
      />
      {/* Outside FitRow: a ready update and the notices never fold into More. */}
      <UpdateReady />
      <NoticesItem />
    </footer>
  );
}
