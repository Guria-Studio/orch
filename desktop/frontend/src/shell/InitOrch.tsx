import { useState } from "react";
import { LoaderCircle, Sparkles } from "lucide-react";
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

// A folder that is not an orch project yet: what orch adds, and the button.
export function InitOrch({ workspace, onDone, onCancel }: { workspace: Workspace; onDone: () => void; onCancel: () => void }) {
  const [busy, setBusy] = useState(false);
  const [output, setOutput] = useState("");
  const [error, setError] = useState("");
  const run = async () => {
    setBusy(true);
    setError("");
    try {
      setOutput(await Projects.InitOrch(workspace.root));
      onDone();
    } catch (err) {
      setError(String((err as Error)?.message ?? err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="flex h-full items-center justify-center overflow-y-auto">
      <div className="w-[34rem] px-6 py-8">
        <div className="mb-4 flex items-center gap-3">
          <div className="flex size-10 items-center justify-center rounded-xl bg-accent/15 text-accent-soft">
            <Sparkles className="size-5" />
          </div>
          <div>
            <h2 className="text-lg font-semibold tracking-tight">Set up orch in {workspace.name}</h2>
            <p className="font-mono text-2xs text-muted-fg">{workspace.root}</p>
          </div>
        </div>
        <p className="mb-4 text-sm text-fg/85">
          orch turns this folder into a project: plan work as tasks, run agents on them in parallel (each in its own git worktree), and follow
          them here — tasks, changes, budget. Conversations work without it.
        </p>
        {!output && (
          <>
            <p className="mb-2 text-xs font-semibold text-muted-fg/80">It runs `orch init` here, which writes:</p>
            <ul className="mb-5 divide-y divide-line rounded-lg border border-line text-[13px]">
              {writes.map(([path, what]) => (
                <li key={path} className="flex gap-3 px-3 py-1.5">
                  <span className="w-56 shrink-0 font-mono text-2xs text-fg/90">{path}</span>
                  <span className="text-2xs text-muted-fg">{what}</span>
                </li>
              ))}
            </ul>
            <div className="flex justify-end gap-2">
              <button type="button" onClick={onCancel} className="rounded-md px-4 py-2 text-sm text-muted-fg hover:text-fg">
                Not now
              </button>
              <button
                type="button"
                disabled={busy}
                onClick={() => void run()}
                className="inline-flex items-center gap-2 rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90 disabled:opacity-60"
              >
                {busy && <LoaderCircle className="size-3.5 animate-spin" />}
                Initialize orch
              </button>
            </div>
          </>
        )}
        {error && <pre className="mt-4 rounded-md border border-red-500/30 bg-red-500/10 p-3 text-2xs whitespace-pre-wrap text-red-300 select-text">{error}</pre>}
        {output && (
          <>
            <p className="mb-2 text-sm text-emerald-400">Done: {workspace.name} is an orch project.</p>
            <pre className="max-h-64 overflow-auto rounded-md border border-line bg-card p-3 text-2xs whitespace-pre-wrap text-fg/80 select-text">{output}</pre>
          </>
        )}
      </div>
    </div>
  );
}
