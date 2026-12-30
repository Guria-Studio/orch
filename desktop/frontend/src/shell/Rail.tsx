import { BadgeCheck, Bot, ListTodo, PanelLeft, Puzzle, Settings, type LucideIcon } from "lucide-react";
import type { AttentionItem } from "../attention";
import { useT, type MessageKey } from "../i18n";
import { AttentionButton } from "./AttentionButton";
import { RailTooltip } from "./RailTooltip";

export type RailView = "tasks" | "quality" | "agents" | "skills";

export type RailProps = {
  view: RailView | "settings" | null;
  panelShown: boolean;
  onTogglePanel: () => void;
  onView: (v: RailView) => void;
  onSettings: () => void;
  attention: AttentionItem[];
  onOpenTask: (projectBase: string, taskId: string) => void;
  onOpenProject?: (projectBase: string) => void; // for a run that died
};

type Copy = { name: MessageKey; shortcut?: string; Icon: LucideIcon };

// Every key a literal, so a typo fails `tsc` instead of rendering a key. The
// shortcut is the tooltip's Kbd, not part of the name.
const COPY = {
  // Projects is a toggle: its name says what a click will do (see below).
  projectsHide: { name: "rail.projects.hide", shortcut: "⌘B", Icon: PanelLeft },
  projectsShow: { name: "rail.projects.show", shortcut: "⌘B", Icon: PanelLeft },
  tasks: { name: "rail.tasks", shortcut: "⇧⌘T", Icon: ListTodo },
  quality: { name: "rail.quality", Icon: BadgeCheck },
  agents: { name: "rail.agents", Icon: Bot },
  skills: { name: "rail.skills", Icon: Puzzle },
  settings: { name: "rail.settings", shortcut: "⌘,", Icon: Settings },
} as const satisfies Record<string, Copy>;

const BUTTON =
  "relative flex size-9 items-center justify-center rounded-md outline-none transition-colors hover:bg-accent focus-visible:ring-2 focus-visible:ring-accent";
// One text colour per state: of two on one element the stylesheet's order wins.
const IDLE = "text-muted-fg hover:text-fg";
const CURRENT = "bg-accent text-fg";

// The window's left edge: a drag cell for the macOS traffic lights, one button
// per view (Projects toggles the panel beside it) and Settings at the bottom.
export function Rail(p: RailProps) {
  const t = useT();

  const button = (key: keyof typeof COPY, onClick: () => void, extra?: { pressed?: boolean; current?: boolean }) => {
    const { name, shortcut, Icon }: Copy = COPY[key];
    const label = t(name);
    return (
      <RailTooltip label={label} shortcut={shortcut}>
        {(tip) => (
          <button
            type="button"
            ref={tip.ref}
            aria-label={label}
            aria-describedby={tip["aria-describedby"]}
            aria-pressed={extra?.pressed}
            aria-current={extra?.current ? "page" : undefined}
            className={`${BUTTON} ${extra?.current || extra?.pressed ? CURRENT : IDLE}`}
            onPointerEnter={tip.onPointerEnter}
            onPointerLeave={tip.onPointerLeave}
            onPointerDown={tip.onPointerDown}
            onFocus={tip.onFocus}
            onBlur={tip.onBlur}
            onKeyDown={tip.onKeyDown}
            onClick={() => {
              tip.onClick();
              onClick();
            }}
          >
            <Icon className="size-4" strokeWidth={1.75} aria-hidden />
          </button>
        )}
      </RailTooltip>
    );
  };

  const view = (v: RailView) => button(v, () => p.onView(v), { current: p.view === v });

  return (
    <nav aria-label={t("rail.label")} className="flex w-[var(--rail-w)] shrink-0 flex-col items-center bg-sidebar">
      <div className="drag h-[var(--titlebar-h)] w-full shrink-0" />
      <div className="flex flex-col items-center gap-2">
        {button(p.panelShown ? "projectsHide" : "projectsShow", p.onTogglePanel, { pressed: p.panelShown })}
        {view("tasks")}
        {view("quality")}
        <div className="relative">
          {view("agents")}
          <AttentionButton items={p.attention} onOpenTask={p.onOpenTask} onOpenProject={p.onOpenProject} />
        </div>
        {view("skills")}
      </div>
      <div role="separator" aria-orientation="horizontal" className="my-2 w-6 shrink-0 border-t border-line" />
      <div className="mt-auto flex flex-col items-center pb-2">{button("settings", p.onSettings, { current: p.view === "settings" })}</div>
    </nav>
  );
}
