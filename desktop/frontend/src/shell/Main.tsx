import { useContext, useEffect, useState, type FormEvent } from "react";
import { Folder, Server, X } from "lucide-react";
import { AddProjectContext, AddProjectMenu } from "./AddProject";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { ago, projectBase, type ProjectTasks } from "../api";
import { IconButton, ModelName, StatusDot } from "./bits";
import { shownModel } from "../handover";
import { t as tr, useT, type MessageKey } from "../i18n";
import { errorText } from "../coded";
import { toastError, toasts } from "../toasts";
import type { Selection } from "./Sidebar";
import logo from "../assets/orch.svg";

// The window's keyboard shortcuts, all of them in Settings (the home screen
// hints at four). Labels are keys, named at render time.
export const SHORTCUTS: [MessageKey, string[]][] = [
  ["shell.shortcut.new_conversation", ["⌘", "N"]],
  ["shell.shortcut.new_agent", ["⇧", "⌘", "A"]],
  ["shell.shortcut.new_terminal", ["⌘", "T"]],
  ["shell.shortcut.new_browser", ["⇧", "⌘", "L"]],
  ["shell.shortcut.tasks", ["⇧", "⌘", "T"]],
  ["shell.shortcut.add_project", ["⌘", "O"]],
  ["shell.shortcut.close_tab", ["⌘", "W"]],
  ["shell.shortcut.prev_next_tab", ["⇧", "⌘", "[ ]"]],
  ["shell.shortcut.prev_next_conversation", ["⇧", "⌘", "↑ ↓"]],
  ["shell.shortcut.toggle_sidebar", ["⌘", "B"]],
  ["shell.shortcut.toggle_panel", ["⌥", "⌘", "B"]],
  ["shell.shortcut.search", ["⌘", "K"]],
  ["shell.shortcut.settings", ["⌘", ","]],
  ["shell.shortcut.note", ["⌘", "↵"]],
];

// The setup, after Orca's landing: logo tile and the folders orch watches.
// Shown with no projects yet, or when asked; otherwise the window opens on
// the home screen (Home.tsx). onServers, when given, offers a server instead
// (Settings > Servers with its add dialog open).
export function Landing({ onChanged, onServers }: { onChanged: () => void; onServers?: () => void }) {
  const t = useT();
  return (
    <div className="flex h-full items-center justify-center overflow-y-auto">
      <div className="flex w-full max-w-lg min-w-0 flex-col items-center gap-4 px-6 py-8">
        <div className="flex size-20 items-center justify-center rounded-2xl border border-line-strong bg-[#09090b] shadow-lg shadow-black/40">
          <img src={logo} alt="" className="size-12" />
        </div>
        <h1 className="text-4xl font-bold tracking-tight">orch</h1>
        <ProjectsSetup onChanged={onChanged} />
        {onServers && (
          <button type="button" onClick={onServers} className="flex items-center gap-1.5 text-xs text-muted-fg/80 hover:text-fg">
            <Server className="size-3.5" strokeWidth={1.75} /> {t("home.servers.connect_first")}
          </button>
        )}
      </div>
    </div>
  );
}

// Picks a folder with the system's dialog and adds it; "" when cancelled.
export async function addFolder(): Promise<string> {
  const path = await Projects.ChooseFolder();
  if (path) await Projects.Add(path);
  return path;
}

// The folders orch watches: added with the "Add project" menu (or typed, for
// a glob such as ~/code/*), removed one by one. What an action reports is a
// toast; a typed folder or glob that is refused says so under its field.
export function ProjectsSetup({ onChanged, hint = true }: { onChanged: () => void; hint?: boolean }) {
  const t = useT();
  const [paths, setPaths] = useState<string[]>([]);
  const [glob, setGlob] = useState("");
  const [globError, setGlobError] = useState("");
  const reload = async () => {
    const st = await Projects.Status();
    setPaths(st.paths ?? []);
    if (st.error) toasts.push({ kind: "error", text: tr("shell.folders.not_loaded", { error: st.error }), detail: st.error });
  };
  // Read again after each project the "Add project" menu added.
  const { added } = useContext(AddProjectContext);
  useEffect(() => {
    reload().catch((err) => toastError(err));
  }, [added]);
  const run = async (action: () => Promise<unknown>) => {
    try {
      await action();
      await reload();
      onChanged();
    } catch (err) {
      toastError(err);
    }
  };
  const addGlob = async (e: FormEvent) => {
    e.preventDefault();
    setGlobError("");
    try {
      await Projects.Add(glob);
    } catch (err) {
      return setGlobError(errorText(err));
    }
    setGlob("");
    await run(async () => {}); // reloads the list and tells the window
  };

  return (
    <div className="mt-2 flex w-full max-w-[28rem] flex-col gap-3">
      {hint && <p className="text-center text-sm text-muted-fg">{t("shell.folders.hint")}</p>}
      {paths.length > 0 && (
        <ul className="divide-y divide-line rounded-lg border border-line">
          {paths.map((path) => (
            <li key={path} className="flex items-center gap-2 px-3 py-2">
              <Folder className="size-4 shrink-0 text-muted-fg" strokeWidth={1.75} />
              <span className="min-w-0 flex-1 truncate font-mono text-xs select-text" title={path}>
                {path}
              </span>
              <IconButton label={t("shell.folders.remove", { path })} onClick={() => void run(() => Projects.Remove(path))}>
                <X className="size-3.5" />
              </IconButton>
            </li>
          ))}
        </ul>
      )}
      <AddProjectMenu variant="button" />
      <form onSubmit={(e) => void addGlob(e)} className="flex gap-2 select-text">
        <input
          value={glob}
          onChange={(e) => (setGlob(e.target.value), setGlobError(""))}
          placeholder={t("shell.folders.glob_placeholder")}
          aria-label={t("shell.folders.glob_label")}
          title={t("shell.folders.glob_placeholder")}
          aria-invalid={globError ? true : undefined}
          aria-describedby={globError ? "folders-glob-error" : undefined}
          className="min-w-0 flex-1 rounded-md border border-line-strong bg-card px-3 py-2 font-mono text-[13px] outline-none focus:border-accent"
        />
        <button type="submit" disabled={!glob.trim()} className="rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90 disabled:opacity-40">
          {t("shell.folders.add")}
        </button>
      </form>
      {globError && (
        <p id="folders-glob-error" role="alert" className="-mt-1 text-xs text-red-400 select-text">
          {globError}
        </p>
      )}
    </div>
  );
}

// Every task across projects, newest first; "agents" keeps the running ones.
export function TaskList({ projects, running, onSelect }: { projects: ProjectTasks[]; running: boolean; onSelect: (s: Selection) => void }) {
  const tr = useT();
  const rows = projects
    .flatMap((p) => p.tasks.map((t) => ({ p, t })))
    .filter(({ t }) => (running ? t.status === "in-progress" : t.status !== "done"))
    .sort((a, b) => Date.parse(b.t.last_updated || "0") - Date.parse(a.t.last_updated || "0"));
  return (
    <div className="h-full overflow-y-auto p-6">
      <h2 className="mb-4 text-lg font-semibold tracking-tight">{tr(running ? "shell.list.agents_at_work" : "shell.list.open_tasks")}</h2>
      {rows.length === 0 ? (
        <p className="text-sm text-muted-fg">{tr(running ? "shell.list.no_agent" : "shell.list.nothing_open")}</p>
      ) : (
        // The rows share their columns, as Home's do. In a narrow pane what
        // follows the title goes below it.
        <ul className="@container grid grid-cols-[auto_fit-content(5rem)_minmax(0,1fr)_auto] gap-x-3 divide-y divide-line rounded-lg border border-line">
          {rows.map(({ p, t }) => {
            const project = p.project_name || p.project_id;
            return (
              <li key={`${projectBase(p)}/${t.id}`} className="col-span-full grid grid-cols-subgrid">
                <button
                  type="button"
                  onClick={() => onSelect({ project: projectBase(p), task: t.id })}
                  className="col-span-full grid grid-cols-subgrid items-center px-3 py-2 text-left hover:bg-white/5"
                >
                  <StatusDot status={t.status} />
                  <span title={t.id} className="truncate font-mono text-2xs text-muted-fg">{t.id}</span>
                  <span title={t.title} className="truncate text-[13px] @max-[340px]:col-span-2">{t.title}</span>
                  <span className="flex min-w-0 items-center justify-end gap-x-3 text-2xs text-muted-fg @max-[340px]:col-span-2 @max-[340px]:col-start-3 @max-[340px]:flex-wrap @max-[340px]:justify-start">
                    <span title={project} className="max-w-32 truncate">{project}</span>
                    {t.model && (
                      <span title={shownModel(t).model} className="max-w-28">
                        <ModelName task={t} className="font-mono text-3xs" />
                      </span>
                    )}
                    <span className="min-w-8 text-right text-[10px] tabular-nums text-muted-fg/70">{ago(t.last_updated)}</span>
                  </span>
                </button>
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}
