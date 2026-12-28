import { useModal } from "./useModal";
import { useCallback, useEffect, useRef, useState } from "react";
import { Check, LoaderCircle, Sparkles, X } from "lucide-react";
import { ChatService, Projects } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import type { Workspace } from "../api";
import { useT, type MessageKey } from "../i18n";
import { optionsFor, stateOf, type Choice, type ListState, type Recipe } from "../recipes";
import { errorToast, toasts } from "../toasts";
import { RecipePicker } from "./RecipePicker";
import { placeText } from "../hosts";

// What `orch init` writes, shown before it runs: it changes the person's
// repository, so nothing is written without their yes.
const writes: [string, MessageKey][] = [
  ["tasks.json", "shell.init.writes.tasks"],
  [".orchestrator/", "shell.init.writes.orchestrator"],
  ["specs/", "shell.init.writes.specs"],
  ["AGENTS.md, .mcp.json", "shell.init.writes.agents"],
  ["scripts/task-*.sh", "shell.init.writes.scripts"],
  [".github/workflows/orch-ci.yml", "shell.init.writes.ci"],
  [".claude/settings.json", "shell.init.writes.claude"],
];

type Phase = "confirm" | "running" | "done" | "failed";

// Setting orch up in a folder, as a dialog: what it writes, yes, then
// progress while `orch init` runs; on success it closes by itself and the
// window refreshes the folder's tasks and files (onDone). A run that fails is
// a toast, its output behind Details, and the dialog offers to try again.
export function InitOrchDialog({ workspace, onClose, onDone }: { workspace: Workspace; onClose: () => void; onDone: () => void }) {
  const t = useT();
  const [phase, setPhase] = useState<Phase>("confirm");
  const [step, setStep] = useState(0);
  const [recipe, setRecipe] = useState<Recipe>("simple");
  const [choice, setChoice] = useState<Choice>({ exec: "", review: "", provider: "" });
  const [list, setList] = useState<ListState>({ kind: "loading" });
  const [agents, setAgents] = useState<string[] | null>(null);

  // The CLIs' lists, asked of the folder's host: also how an orch too old for
  // recipes is known.
  const asked = useRef(0);
  const readModels = useCallback(async () => {
    const n = ++asked.current;
    setList({ kind: "loading" });
    let next: ListState;
    try {
      next = stateOf({ list: await Projects.RecipeModels(workspace.root) });
    } catch (error) {
      next = stateOf({ error });
    }
    if (n === asked.current) setList(next);
  }, [workspace.root]);
  useEffect(() => void readModels(), [readModels]);
  useEffect(() => {
    let gone = false;
    void (async () => {
      try {
        const found = await ChatService.ConnectedAgents(workspace.root);
        if (!gone) setAgents((found ?? []).map((a) => a.id));
      } catch {
        // Unknown: nothing is said of who reviews.
      }
    })();
    return () => void (gone = true);
  }, [workspace.root]);
  const options = list.kind === "unsupported" ? null : optionsFor(recipe, choice);
  const ready = recipe === "simple" || options !== null;

  // While orch runs, the files it is writing, one after another: orch init
  // is one call, so this is the list it works through, not a live report.
  useEffect(() => {
    if (phase !== "running") return;
    const timer = setInterval(() => setStep((s) => Math.min(s + 1, writes.length - 1)), 350);
    return () => clearInterval(timer);
  }, [phase]);

  useEffect(() => {
    // Economic and Own leave something to do, so their words stay.
    if (phase !== "done" || recipe !== "simple") return;
    const timer = setTimeout(onClose, 1200);
    return () => clearTimeout(timer);
  }, [phase, onClose, recipe]);

  const run = async () => {
    setPhase("running");
    setStep(0);
    try {
      // Simple writes what init writes, which every orch knows.
      if (recipe === "simple" || !options) await Projects.InitOrch(workspace.root);
      else await Projects.InitOrchWithRecipe(workspace.root, options);
      setPhase("done");
      onDone();
    } catch (err) {
      toasts.push({ ...errorToast(err), text: t("shell.init.failed") });
      setPhase("failed");
    }
  };

  const busy = phase === "running";
  const { box, first } = useModal(() => !busy && onClose());
  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/60 backdrop-blur-[2px]"
      onMouseDown={(e) => e.target === e.currentTarget && !busy && onClose()}
      role="presentation"
    >
      <div ref={box} role="dialog" aria-modal="true" aria-labelledby="init-title" className="max-h-[90vh] w-[32rem] overflow-y-auto rounded-xl border border-line-strong bg-card p-5 shadow-2xl shadow-black/60">
        <div className="mb-3 flex items-center gap-3">
          <div className="flex size-9 items-center justify-center rounded-lg bg-accent/15 text-accent-soft">
            {phase === "done" ? <Check className="size-5 text-emerald-400" /> : <Sparkles className="size-5" />}
          </div>
          <div className="min-w-0 flex-1">
            <h2 id="init-title" className="text-base font-semibold tracking-tight">
              {t(phase === "done" ? "shell.init.done_title" : "shell.init.title", { name: workspace.name })}
            </h2>
            <p className="truncate font-mono text-2xs text-muted-fg" title={placeText(workspace.root)}>{placeText(workspace.root)}</p>
          </div>
          {!busy && (
            <button ref={first} type="button" aria-label={t("common.close")} title={t("common.close")} onClick={onClose} className="rounded p-1 text-muted-fg hover:bg-white/10 hover:text-fg">
              <X className="size-4" />
            </button>
          )}
        </div>

        {phase === "confirm" && (
          <p className="mb-3 text-sm text-fg/85">
            {t("shell.init.intro")}
          </p>
        )}
        {phase === "confirm" &&
          (list.kind === "unsupported" ? (
            <p className="mb-3 text-xs text-muted-fg">{list.error}</p>
          ) : (
            <RecipePicker recipe={recipe} onRecipe={setRecipe} choice={choice} onChoice={setChoice} list={list} agents={agents} onRetry={() => void readModels()} />
          ))}
        {phase === "done" && recipe !== "simple" && <p className="mb-3 text-sm text-amber-300">{t("shell.init.recipe.approve")}</p>}
        {phase === "running" && <p className="mb-3 text-sm text-fg/85">{t("shell.init.installing")}</p>}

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
                  <span className="truncate text-2xs text-muted-fg" title={t(what)}>{t(what)}</span>
                </li>
              );
            })}
          </ul>
        )}


        <div className="flex justify-end gap-2">
          {(phase === "confirm" || phase === "failed") && (
            <>
              <button type="button" onClick={onClose} className="rounded-md px-4 py-2 text-sm text-muted-fg hover:text-fg">
                {t("shell.init.not_now")}
              </button>
              <button type="button" autoFocus disabled={!ready} onClick={() => void run()} className="rounded-md bg-accent px-4 py-2 text-sm font-medium text-white hover:bg-accent/90 disabled:opacity-40">
                {t(phase === "failed" ? "shell.init.try_again" : "shell.init.initialize")}
              </button>
            </>
          )}
          {busy && (
            <span className="flex items-center gap-2 text-xs text-muted-fg">
              <LoaderCircle className="size-3.5 animate-spin" /> {t("shell.init.running")}
            </span>
          )}
          {phase === "done" && <span className="text-xs text-emerald-400">{t("shell.init.done")}</span>}
        </div>
      </div>
    </div>
  );
}
