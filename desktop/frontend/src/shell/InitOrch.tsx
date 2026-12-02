import { useEffect, useState } from "react";
import { Check, LoaderCircle, Sparkles, X } from "lucide-react";
import { Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Workspace } from "../api";

// What `orch init` writes, shown before it runs: it changes the person's
// repository, so nothing is written without their yes.
const writes: [string, string][] = [
  ["tasks.json", "the task graph agents work through"],
  [".orchestrator/", "config, model routes, budgets and run state"],
  ["specs/", "where plans become tasks (orch atomize)"],
  ["AGENTS.md, .mcp.json", "how agents talk to orch"],
  ["scripts/task-*.sh", "how agents report a task done or blocked"],
  [".github/workflows/orch-ci.yml", "a CI workflow for agents' pull requests"],
  [".claude/settings.json", "orch's tools allowed for Claude (an existing file is extended)"],
];

type Phase = "confirm" | "running" | "done" | "failed";

// Setting orch up in a folder, as a dialog: what it writes, yes, then
// progress while `orch init` runs; on success it closes by itself and the
// window refreshes the folder's tasks and files (onDone).
export function InitOrchDialog({ workspace, onClose, onDone }: { workspace: Workspace; onClose: () => void; onDone: () => void }) {
  const [phase, setPhase] = useState<Phase>("confirm");
  const [error, setError] = useState("");
  const [step, setStep] = useState(0);

  // While orch runs, the files it is writing, one after another: orch init
  // is one call, so this is the list it works through, not a live report.
  useEffect(() => {
    if (phase !== "running") return;
    const t = setInterval(() => setStep((s) => Math.min(s + 1, writes.length - 1)), 350);
    return () => clearInterval(t);
  }, [phase]);

  useEffect(() => {
    if (phase !== "done") return;
    const t = setTimeout(onClose, 1200);
    return () => clearTimeout(t);
  }, [phase, onClose]);

  const run = async () => {
    setPhase("running");
    setStep(0);
    setError("");
    try {
      await Projects.InitOrch(workspace.root);
      setPhase("done");
      onDone();
    } catch (err) {
      setError(String((err as Error)?.message ?? err));
      setPhase("failed");
    }
  };

  const busy = phase === "running";
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]"
      onMouseDown={(e) => e.target === e.currentTarget && !busy && onClose()}
      onKeyDown={(e) => e.key === "Escape" && !busy && onClose()}
      role="presentation"
    >
      <div role="dialog" aria-modal="true" aria-labelledby="init-title" className="w-[32rem] rounded-xl border border-line-strong bg-card p-5 shadow-2xl shadow-black/60">
        <div className="mb-3 flex items-center gap-3">
          <div className="flex size-9 items-center justify-center rounded-lg bg-accent/15 text-accent-soft">
            {phase === "done" ? <Check className="size-5 text-emerald-400" /> : <Sparkles className="size-5" />}
          </div>
          <div className="min-w-0 flex-1">
            <h2 id="init-title" className="text-base font-semibold tracking-tight">
              {phase === "done" ? `${workspace.name} is an orch project` : `Set up orch in ${workspace.name}`}
            </h2>
            <p className="truncate font-mono text-2xs text-muted-fg">{workspace.root}</p>
          </div>
          {!busy && (
            <button type="button" aria-label="Close" onClick={onClose} className="rounded p-1 text-muted-fg hover:bg-white/10 hover:text-fg">
              <X className="size-4" />
            </button>
          )}
        </div>

        {phase === "confirm" && (
          <p className="mb-3 text-sm text-fg/85">
            orch turns this folder into a project: plan work as tasks and run agents on them in parallel, each in its own git worktree. It writes:
          </p>
        )}
        {phase === "running" && <p className="mb-3 text-sm text-fg/85">Installing orch — writing its files…</p>}

        {phase !== "failed" && (
          <ul className="mb-4 space-y-1 rounded-lg border border-line bg-bg/60 p-2.5 text-[13px]">
            {writes.map(([path, what], i) => {
              const state = phase === "done" || (busy && i < step) ? "done" : busy && i === step ? "now" : "todo";
              return (
                <li key={path} className="flex items-center gap-2.5">
                  <span className="flex size-4 shrink-0 items-center justify-center">
                    {state === "done" ? (
                      <Check className="size-3.5 text-emerald-400" />
                    ) : state === "now" ? (
                      <LoaderCircle className="size-3.5 animate-spin text-accent-soft" />
                    ) : (
                      <span className="size-1.5 rounded-full bg-muted-fg/40" />
                    )}
                  </span>
                  <span className={`w-52 shrink-0 font-mono text-2xs ${state === "todo" && busy ? "text-muted-fg" : "text-fg/90"}`}>{path}</span>
                  <span className="truncate text-2xs text-muted-fg">{what}</span>
                </li>
              );
            })}
          </ul>
        )}

        {phase === "failed" && (
          <pre className="mb-4 max-h-56 overflow-auto rounded-md border border-red-500/30 bg-red-500/10 p-3 text-2xs whitespace-pre-wrap text-red-300 select-text">{error}</pre>
        )}

        <div className="flex justify-end gap-2">
          {(phase === "confirm" || phase === "failed") && (
            <>
              <button type="button" onClick={onClose} className="rounded-md px-4 py-2 text-sm text-muted-fg hover:text-fg">
                Not now
              </button>
              <button type="button" autoFocus onClick={() => void run()} className="rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90">
                {phase === "failed" ? "Try again" : "Initialize orch"}
              </button>
            </>
          )}
          {busy && (
            <span className="flex items-center gap-2 text-xs text-muted-fg">
              <LoaderCircle className="size-3.5 animate-spin" /> running orch init
            </span>
          )}
          {phase === "done" && <span className="text-xs text-emerald-400">Done — refreshing the folder</span>}
        </div>
      </div>
    </div>
  );
}
