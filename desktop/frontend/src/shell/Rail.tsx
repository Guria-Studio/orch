import { BadgeCheck, Bot, ListTodo, PanelLeft, Puzzle, Settings, type LucideIcon } from "lucide-react";
import type { AttentionItem } from "../attention";
import { useT, type MessageKey } from "../i18n";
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

type Copy = { name: MessageKey; tip: MessageKey; Icon: LucideIcon };

// Every key a literal, so a typo fails `tsc` instead of rendering a key.
const COPY = {
  projects: { name: "rail.projects", tip: "rail.projects.tip", Icon: PanelLeft },
  tasks: { name: "rail.tasks", tip: "rail.tasks.tip", Icon: ListTodo },
  quality: { name: "rail.quality", tip: "rail.quality.tip", Icon: BadgeCheck },
  agents: { name: "rail.agents", tip: "rail.agents.tip", Icon: Bot },
  skills: { name: "rail.skills", tip: "rail.skills.tip", Icon: Puzzle },
  settings: { name: "rail.settings", tip: "rail.settings.tip", Icon: Settings },
} as const satisfies Record<string, Copy>;

const BUTTON =
  "relative flex size-9 items-center justify-center rounded-md text-muted-foreground outline-none transition-colors hover:bg-accent hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring";
const CURRENT = "bg-accent text-foreground";

// The window's left edge: a drag cell for the macOS traffic lights, one button
// per view (Projects toggles the panel beside it) and Settings at the bottom.
export function Rail(p: RailProps) {
  const t = useT();

  const button = (key: keyof typeof COPY, onClick: () => void, extra?: { pressed?: boolean; current?: boolean }) => {
    const { name, tip, Icon } = COPY[key];
    return (
      <button
        type="button"
        aria-label={t(name)}
        title={t(tip)}
        aria-pressed={extra?.pressed}
        aria-current={extra?.current ? "page" : undefined}
        className={`${BUTTON} ${extra?.current || extra?.pressed ? CURRENT : ""}`}
        onClick={onClick}
      >
        <Icon className="size-4" strokeWidth={1.75} aria-hidden />
      </button>
    );
  };

  const view = (v: RailView) => button(v, () => p.onView(v), { current: p.view === v });

  return (
    <nav aria-label={t("rail.label")} className="flex w-[var(--rail-w)] shrink-0 flex-col items-center bg-sidebar">
      <div className="drag h-[var(--titlebar-h)] w-full shrink-0" />
      <div className="flex flex-col items-center gap-1">
        {button("projects", p.onTogglePanel, { pressed: p.panelShown })}
        {view("tasks")}
        {view("quality")}
        <div className="relative">
          {view("agents")}
          <AttentionButton items={p.attention} onOpenTask={p.onOpenTask} />
        </div>
        {view("skills")}
      </div>
      <div className="mt-auto flex flex-col items-center pb-2">{button("settings", p.onSettings, { current: p.view === "settings" })}</div>
    </nav>
  );
}
