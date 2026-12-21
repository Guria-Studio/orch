import { useRef } from "react";
import type { TaskWorktree } from "../models";
import { useRovingRows } from "../rovingRows";
import { HidingRow } from "./HidingRow";
import type { Conversation } from "../chat";
import type { ServerInfo } from "../servers";
import type { SidebarModel } from "../sidebarModel";
import { CheckoutChats } from "./CheckoutChats";
import { HostGroup } from "./HostGroup";
import { ProjectRow } from "./ProjectRow";
import { ROW_ICON_VARS } from "./rowIcons";
import { SidebarRow } from "./SidebarRow";
import type { View } from "./Sidebar";

type Props = {
  model: SidebarModel;
  activeRoot: string;
  chatId: string;
  view: View;
  conversations: Conversation[];
  servers: ServerInfo[];
  onWorkspace: (root: string) => void;
  onOpenWorktree: (projectRoot: string, wt: TaskWorktree) => void;
  onOpenTerminal: (root: string) => void;
  onConversation: (id: string) => void;
  onNewConversation: (root: string) => void;
  onInitOrch: (root: string) => void;
  onConnectServer?: (id: string) => void;
  onToggleHost: (host: string) => void;
  onToggleProject: (root: string) => void;
  foldedHosts: ReadonlySet<string>;
  foldedProjects: ReadonlySet<string>;
  openCheckouts: ReadonlySet<string>;
  onToggleCheckout: (root: string) => void;
  onExpandHidden: (root: string) => void;
  onDismissHint: (root: string) => void;
};

// The projects by host (docs/arch/005 C12): each host's group, each project's
// row, its checkout row and, when that is open, its conversations. The worktree
// rows and the hiding row come with F14 (`servers`, `onOpenWorktree`,
// `onExpandHidden` and `onDismissHint` are theirs).
export function ProjectTree(props: Props) {
  const { model, activeRoot, chatId, view } = props;
  const container = useRef<HTMLDivElement>(null);
  useRovingRows(container);
  return (
    <div ref={container} style={ROW_ICON_VARS}>
      {model.groups.map((g) => (
        <HostGroup key={g.host} group={g} folded={props.foldedHosts.has(g.host)} onToggle={() => props.onToggleHost(g.host)} onConnect={props.onConnectServer && (() => props.onConnectServer?.(g.host))}>
          {g.projects.map((p) => (
            <div key={p.root} className="mb-1">
              <ProjectRow
                project={p}
                stale={g.stale}
                folded={props.foldedProjects.has(p.root)}
                onToggle={() => props.onToggleProject(p.root)}
                onNewConversation={() => props.onNewConversation(p.root)}
                onInitOrch={() => props.onInitOrch(p.root)}
              />
              {!props.foldedProjects.has(p.root) && (
                <>
                  <SidebarRow
                    row={p.checkout}
                    active={activeRoot === p.root}
                    expanded={props.openCheckouts.has(p.root)}
                    onToggle={() => props.onToggleCheckout(p.root)}
                    onOpen={() => props.onWorkspace(p.root)}
                    onOpenTerminal={() => props.onOpenTerminal(p.root)}
                    prState={p.prState}
                    prDetail={p.prDetail}
                  />
                  {props.openCheckouts.has(p.root) && (
                    <CheckoutChats ids={p.conversations} conversations={props.conversations} chatId={view === "chat" ? chatId : ""} onConversation={props.onConversation} />
                  )}
                  {p.worktrees.map((w) => (
                    <SidebarRow
                      key={w.key}
                      row={w}
                      active={activeRoot === w.root}
                      onOpen={() => props.onOpenWorktree(p.root, { taskId: w.taskId ?? "", root: w.root, branch: w.branch, legacy: false })}
                      onOpenTerminal={() => props.onOpenTerminal(w.root)}
                    />
                  ))}
                  {p.showHint && <HidingRow projectRoot={p.root} count={p.hidden.length} onExpand={() => props.onExpandHidden(p.root)} onDismiss={() => props.onDismissHint(p.root)} />}
                </>
              )}
            </div>
          ))}
        </HostGroup>
      ))}
    </div>
  );
}
