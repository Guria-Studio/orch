import { BadgeCheck, Bot, FolderTree, ListTodo, Puzzle, Settings } from "lucide-react";
import type { AttentionItem } from "../attention";
import { useT } from "../i18n";
import { AttentionButton } from "./AttentionButton";

export type RailView = "tasks" | "quality" | "agents" | "skills";

export type RailProps = {
  view: RailView | "settings" | null;
  panelShown: boolean;
  onTogglePanel: () => void;
  onView: (v: RailView) => void;
  onSettings: () => void;
  attention: AttentionItem[];
  onOpenTask: (projectBase: string, taskId: string) => void;
};

// The window's left edge: one button per view, Projects toggling the panel
// beside it. Bare for now; F12.2 styles it and adds tooltips and aria-current.
export function Rail(p: RailProps) {
  const t = useT();
  const icon = "size-4";
  return (
    <nav aria-label={t("shell.sidebar.projects")} className="flex w-[var(--rail-w)] shrink-0 flex-col items-center gap-1 bg-sidebar pt-[var(--titlebar-h)]">
      <button type="button" aria-label={t("shell.sidebar.projects")} aria-pressed={p.panelShown} onClick={p.onTogglePanel}>
        <FolderTree className={icon} strokeWidth={1.75} />
      </button>
      <button type="button" aria-label={t("shell.sidebar.tasks")} onClick={() => p.onView("tasks")}>
        <ListTodo className={icon} strokeWidth={1.75} />
      </button>
      <button type="button" aria-label={t("shell.sidebar.quality")} onClick={() => p.onView("quality")}>
        <BadgeCheck className={icon} strokeWidth={1.75} />
      </button>
      <div className="relative">
        <button type="button" aria-label={t("shell.sidebar.agents")} onClick={() => p.onView("agents")}>
          <Bot className={icon} strokeWidth={1.75} />
        </button>
        <AttentionButton items={p.attention} onOpenTask={p.onOpenTask} />
      </div>
      <button type="button" aria-label={t("shell.sidebar.skills")} onClick={() => p.onView("skills")}>
        <Puzzle className={icon} strokeWidth={1.75} />
      </button>
      <span className="mt-auto" />
      <button type="button" aria-label={t("shell.sidebar.settings")} onClick={p.onSettings}>
        <Settings className={icon} strokeWidth={1.75} />
      </button>
    </nav>
  );
}
