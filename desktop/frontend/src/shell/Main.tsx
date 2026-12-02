import { useEffect, useState, type FormEvent } from "react";
import { Folder, FolderCog, FolderPlus, MessageSquarePlus, X } from "lucide-react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { ago, type ProjectTasks } from "../api";
import { IconButton, Kbd, StatusDot } from "./bits";
import { useT, type MessageKey } from "../i18n";
import type { Selection } from "./Sidebar";
import logo from "../assets/orch.svg";

// The window's keyboard shortcuts: the landing shows the first ones,
// Settings all of them. Labels are keys, named at render time.
export const SHORTCUTS: [MessageKey, string[]][] = [
  ["shell.shortcut.new_conversation", ["⌘", "N"]],
  ["shell.shortcut.add_folder", ["⌘", "O"]],
  ["shell.shortcut.close_tab", ["⌘", "W"]],
  ["shell.shortcut.prev_next_tab", ["⇧", "⌘", "[ ]"]],
  ["shell.shortcut.prev_next_conversation", ["⇧", "⌘", "↑ ↓"]],
  ["shell.shortcut.toggle_sidebar", ["⌘", "B"]],
  ["shell.shortcut.toggle_panel", ["⌥", "⌘", "B"]],
  ["shell.shortcut.search", ["⌘", "K"]],
  ["shell.shortcut.settings", ["⌘", ","]],
  ["shell.shortcut.note", ["⌘", "↵"]],
];

const button =
  "inline-flex items-center gap-1.5 rounded-md border border-line-strong bg-muted/70 px-4 py-2 text-sm font-medium hover:bg-hover disabled:opacity-40 disabled:hover:bg-muted/70";

// The landing, after Orca's: logo tile, what to do next, the shortcuts. With
// no projects yet (or when asked) it is the setup.
export function Landing({ setup, notice, onSetup, onAdd, onNew, onChanged }: { setup: boolean; notice: string; onSetup: () => void; onAdd: () => void; onNew: () => void; onChanged: () => void }) {
  const t = useT();
  return (
    <div className="flex h-full items-center justify-center overflow-y-auto">
      <div className="flex max-w-lg flex-col items-center gap-4 px-6 py-8">
        <div className="flex size-20 items-center justify-center rounded-2xl border border-line-strong bg-[#09090b] shadow-lg shadow-black/40">
          <img src={logo} alt="" className="size-12" />
        </div>
        <h1 className="text-4xl font-bold tracking-tight">orch</h1>
        {setup ? (
          <ProjectsSetup notice={notice} onChanged={onChanged} />
        ) : (
          <>
            <p className="text-center text-sm text-muted-fg">{t("shell.landing.intro")}</p>
            <div className="mt-2 flex flex-col items-center gap-2.5">
              <button type="button" className={button} onClick={onNew}>
                <MessageSquarePlus className="size-3.5" /> {t("shell.tab.new_conversation")}
              </button>
              <button type="button" className={button} onClick={onAdd}>
                <FolderPlus className="size-3.5" /> {t("shell.landing.add_folder")}
              </button>
              <button type="button" className={button} onClick={onSetup}>
                <FolderCog className="size-3.5" /> {t("shell.landing.manage_folders")}
              </button>
            </div>
            <dl className="mt-6 w-full max-w-xs space-y-2">
              {SHORTCUTS.slice(0, 6).map(([label, keys]) => (
                <div key={label} className="grid grid-cols-[1fr_auto] items-center gap-3">
                  <dt className="text-sm text-muted-fg">{t(label)}</dt>
                  <dd className="flex gap-1">
                    {keys.map((k) => (
                      <Kbd key={k}>{k}</Kbd>
                    ))}
                  </dd>
                </div>
              ))}
            </dl>
          </>
        )}
      </div>
    </div>
  );
}

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// Picks a folder with the system's dialog and adds it; "" when cancelled.
export async function addFolder(): Promise<string> {
  const path = await Projects.ChooseFolder();
  if (path) await Projects.Add(path);
  return path;
}

// The folders orch watches: added with the system picker (or typed, for a
// glob such as ~/code/*), removed one by one.
export function ProjectsSetup({ notice, onChanged }: { notice: string; onChanged: () => void }) {
  const t = useT();
  const [paths, setPaths] = useState<string[]>([]);
  const [glob, setGlob] = useState("");
  const [message, setMessage] = useState("");
  const reload = async () => {
    const st = await Projects.Status();
    setPaths(st.paths ?? []);
    setMessage(st.error ? t("shell.folders.not_loaded", { error: st.error }) : "");
  };
  useEffect(() => {
    void reload().then(() => notice && setMessage(notice));
  }, [notice]);
  const run = async (action: () => Promise<unknown>) => {
    try {
      await action();
      await reload();
      onChanged();
    } catch (err) {
      setMessage(errorText(err));
    }
  };
  const addGlob = (e: FormEvent) => {
    e.preventDefault();
    void run(async () => {
      await Projects.Add(glob);
      setGlob("");
    });
  };

  return (
    <div className="mt-2 flex w-[28rem] flex-col gap-3">
      <p className="text-center text-sm text-muted-fg">{t("shell.folders.hint")}</p>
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
      <button type="button" className={`${button} justify-center`} onClick={() => void run(addFolder)}>
        <FolderPlus className="size-3.5" /> {t("shell.folders.choose")}
      </button>
      <form onSubmit={addGlob} className="flex gap-2 select-text">
        <input
          value={glob}
          onChange={(e) => setGlob(e.target.value)}
          placeholder={t("shell.folders.glob_placeholder")}
          aria-label={t("shell.folders.glob_label")}
          className="min-w-0 flex-1 rounded-md border border-line-strong bg-card px-3 py-2 font-mono text-[13px] outline-none focus:border-accent"
        />
        <button type="submit" disabled={!glob.trim()} className="rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90 disabled:opacity-40">
          {t("shell.folders.add")}
        </button>
      </form>
      {message && <p className="text-center text-xs text-red-400 select-text">{message}</p>}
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
        <ul className="divide-y divide-line rounded-lg border border-line">
          {rows.map(({ p, t }) => (
            <li key={`${p.project_id}/${t.id}`}>
              <button
                type="button"
                onClick={() => onSelect({ project: p.project_id, task: t.id })}
                className="flex w-full items-center gap-3 px-3 py-2 text-left hover:bg-white/5"
              >
                <StatusDot status={t.status} />
                <span className="w-16 shrink-0 font-mono text-2xs text-muted-fg">{t.id}</span>
                <span className="truncate text-[13px]">{t.title}</span>
                <span className="ml-auto shrink-0 text-2xs text-muted-fg">{p.project_name || p.project_id}</span>
                {t.model && <span className="max-w-28 shrink-0 truncate font-mono text-3xs text-muted-fg">{t.model}</span>}
                <span className="w-8 shrink-0 text-right text-[10px] tabular-nums text-muted-fg/70">{ago(t.last_updated)}</span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
