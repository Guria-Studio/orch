import { useCallback, useEffect, useState, type ReactNode } from "react";
import { Bell, Bot, Folder, Info, Keyboard, SquareTerminal } from "lucide-react";
import { ChatService, Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { About, Prefs } from "../../bindings/github.com/Guria-Studio/orch/desktop/models";
import type { Workspace } from "../api";
import { Kbd } from "./bits";
import { ProjectsSetup, SHORTCUTS } from "./Main";

export type Section = "folders" | "agents" | "terminal" | "notifications" | "about" | "shortcuts";

const SECTIONS: { id: Section; label: string; icon: typeof Folder }[] = [
  { id: "folders", label: "Folders", icon: Folder },
  { id: "agents", label: "Agents", icon: Bot },
  { id: "terminal", label: "Terminal", icon: SquareTerminal },
  { id: "notifications", label: "Notifications", icon: Bell },
  { id: "shortcuts", label: "Shortcuts", icon: Keyboard },
  { id: "about", label: "About", icon: Info },
];

const errorText = (err: unknown) => String((err as Error)?.message ?? err);

// The window's preferences (desktop.json, through the Go side), read once
// and again after each save.
export function usePrefs() {
  const [prefs, setPrefs] = useState<Prefs>({ defaultAgent: "", shell: "", fontSize: 0, notificationsOff: false });
  const reload = useCallback(() => Projects.Prefs().then(setPrefs, () => {}), []);
  useEffect(() => void reload(), [reload]);
  return { prefs, reload };
}

// Settings, after Orca's and VS Code's: the sections down the left, one
// shown at a time. Each field saves when it changes (on blur or Enter); a
// refused value says why and keeps the saved one.
export function SettingsPage({
  section,
  onSection,
  notice,
  prefs,
  onSaved,
  onChanged,
  workspaces,
}: {
  section: Section;
  onSection: (s: Section) => void;
  notice: string;
  prefs: Prefs;
  onSaved: () => void;
  onChanged: () => void;
  workspaces: Workspace[];
}) {
  const [error, setError] = useState("");
  useEffect(() => setError(""), [section]);
  const save = async (patch: Partial<Prefs>) => {
    setError("");
    try {
      await Projects.SetPrefs({ ...prefs, ...patch });
    } catch (err) {
      setError(errorText(err));
    }
    onSaved();
  };

  return (
    <div className="flex h-full">
      <nav className="w-48 shrink-0 border-r border-line p-2">
        <h1 className="px-2 pt-2 pb-3 text-sm font-semibold">Settings</h1>
        {SECTIONS.map(({ id, label, icon: Icon }) => (
          <button
            key={id}
            type="button"
            onClick={() => onSection(id)}
            className={`flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-[13px] ${section === id ? "bg-sidebar-accent text-fg" : "text-fg/60 hover:bg-white/5 hover:text-fg"}`}
          >
            <Icon className="size-4" strokeWidth={1.75} /> {label}
          </button>
        ))}
      </nav>
      <div className="min-w-0 flex-1 overflow-y-auto">
        <div className="max-w-2xl px-8 py-8">
          {section === "folders" && (
            <Page title="Folders" hint="Any folder: a code repository, or an orch project (its tasks show too).">
              <ProjectsSetup notice={notice} onChanged={onChanged} />
            </Page>
          )}
          {section === "agents" && <Agents prefs={prefs} workspaces={workspaces} save={save} />}
          {section === "terminal" && (
            <Page title="Terminal" hint="A new terminal tab opens a login shell in the folder in use.">
              <Field label="Shell" hint="Its full path. Empty uses your $SHELL.">
                <TextInput value={prefs.shell ?? ""} placeholder="$SHELL" mono onSave={(shell) => void save({ shell })} />
              </Field>
              <Field label="Font size" hint="8 to 32 px. Empty is 12.">
                <TextInput
                  value={prefs.fontSize ? String(prefs.fontSize) : ""}
                  placeholder="12"
                  type="number"
                  onSave={(v) => void save({ fontSize: v ? Number(v) : 0 })}
                />
              </Field>
            </Page>
          )}
          {section === "notifications" && (
            <Page title="Notifications" hint="orch checks the folders every 15 seconds.">
              <Field label="System notifications" hint="When a project has blocked tasks that need you, and when a run finishes.">
                <Switch on={!prefs.notificationsOff} label="System notifications" onChange={(on) => void save({ notificationsOff: !on })} />
              </Field>
            </Page>
          )}
          {section === "shortcuts" && (
            <Page title="Shortcuts">
              <dl className="divide-y divide-line rounded-lg border border-line">
                {SHORTCUTS.map(([label, keys]) => (
                  <div key={label} className="flex items-center gap-3 px-3 py-2">
                    <dt className="flex-1 text-[13px]">{label}</dt>
                    <dd className="flex gap-1">
                      {keys.map((k) => (
                        <Kbd key={k}>{k}</Kbd>
                      ))}
                    </dd>
                  </div>
                ))}
              </dl>
            </Page>
          )}
          {section === "about" && <AboutSection />}
          {error && <p className="mt-4 text-xs text-red-400 select-text">{error}</p>}
        </div>
      </div>
    </div>
  );
}

// The default agent, picked from what the folders configure (acp.agents) or
// typed as agent[/model].
function Agents({ prefs, workspaces, save }: { prefs: Prefs; workspaces: Workspace[]; save: (p: Partial<Prefs>) => Promise<void> }) {
  const [agents, setAgents] = useState<string[]>([]);
  const roots = workspaces.map((w) => w.root).join("\n");
  useEffect(() => {
    void Promise.all(
      roots
        .split("\n")
        .filter(Boolean)
        .map((r) => ChatService.Agents(r).then((a) => a ?? [], () => [] as string[])),
    ).then((lists) => setAgents([...new Set(lists.flat())].sort()));
  }, [roots]);
  return (
    <Page title="Agents" hint="The agent a new conversation starts with. You can still change it in the conversation.">
      <Field label="Default agent" hint="agent or agent/model. Empty uses the last one you picked.">
        <TextInput value={prefs.defaultAgent ?? ""} placeholder="claude-acp" mono list="settings-agents" onSave={(defaultAgent) => void save({ defaultAgent })} />
        <datalist id="settings-agents">
          {agents.map((a) => (
            <option key={a} value={a} />
          ))}
        </datalist>
      </Field>
      {agents.length > 0 && (
        <div className="flex flex-wrap gap-1.5">
          {agents.map((a) => (
            <button
              key={a}
              type="button"
              onClick={() => void save({ defaultAgent: a })}
              className={`rounded-md border px-2 py-0.5 font-mono text-xs ${a === prefs.defaultAgent ? "border-accent/60 text-accent-soft" : "border-line-strong text-fg/80 hover:bg-muted"}`}
            >
              {a}
            </button>
          ))}
        </div>
      )}
    </Page>
  );
}

function AboutSection() {
  const [about, setAbout] = useState<About | null>(null);
  useEffect(() => void Projects.About().then(setAbout, () => {}), []);
  const row = (label: string, value: ReactNode) => (
    <div className="flex gap-3 px-3 py-2 text-[13px]">
      <dt className="w-32 shrink-0 text-muted-fg">{label}</dt>
      <dd className="min-w-0 break-all select-text">{value}</dd>
    </div>
  );
  return (
    <Page title="About">
      <dl className="divide-y divide-line rounded-lg border border-line">
        {row("orch desktop", about?.version ?? "…")}
        {row(
          "orch CLI",
          about ? (
            about.orch ? (
              <>
                <span className="font-mono text-xs">{about.orch}</span>
                {about.orchVersion && <span className="ml-2 text-muted-fg">{about.orchVersion}</span>}
              </>
            ) : (
              <span className="text-yellow-400">Not on PATH: conversations run without orch's tools.</span>
            )
          ) : (
            "…"
          ),
        )}
        {row("Settings file", <span className="font-mono text-xs">{about?.settings ?? "…"}</span>)}
      </dl>
    </Page>
  );
}

function Page({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="space-y-5">
      <header>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        {hint && <p className="mt-0.5 text-sm text-muted-fg">{hint}</p>}
      </header>
      {children}
    </section>
  );
}

function Field({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="grid grid-cols-[minmax(0,1fr)_16rem] items-center gap-4 border-b border-line pb-4">
      <div>
        <div className="text-[13px] font-medium">{label}</div>
        {hint && <div className="text-xs text-muted-fg">{hint}</div>}
      </div>
      <div className="flex justify-end">{children}</div>
    </div>
  );
}

// An input that saves on blur or Enter when it changed; Escape undoes.
function TextInput({ value, placeholder, type = "text", mono, list, onSave }: { value: string; placeholder?: string; type?: "text" | "number"; mono?: boolean; list?: string; onSave: (v: string) => void }) {
  const [draft, setDraft] = useState(value);
  useEffect(() => setDraft(value), [value]);
  return (
    <input
      value={draft}
      type={type}
      list={list}
      placeholder={placeholder}
      min={type === "number" ? 8 : undefined}
      max={type === "number" ? 32 : undefined}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => draft.trim() !== value && onSave(draft.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") setDraft(value);
      }}
      className={`h-8 w-full rounded-md border border-line-strong bg-bg px-2.5 text-[13px] outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60 ${mono ? "font-mono text-xs" : ""}`}
    />
  );
}

function Switch({ on, label, onChange }: { on: boolean; label: string; onChange: (on: boolean) => void }) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      aria-label={label}
      onClick={() => onChange(!on)}
      className={`relative h-5 w-9 rounded-full transition-colors ${on ? "bg-accent" : "bg-muted"}`}
    >
      <span className={`absolute top-0.5 left-0.5 size-4 rounded-full bg-white transition-transform ${on ? "translate-x-4" : ""}`} />
    </button>
  );
}
