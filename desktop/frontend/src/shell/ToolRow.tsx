import { useId, useState } from "react";
import { ChevronRight, Circle, CircleCheck, CircleDot } from "lucide-react";
import type { Item } from "../chat";
import { hunks, lineDiff } from "../diff";
import { toolLabel, toolState, type ToolState } from "../chatView";
import { useT } from "../i18n";

// The agent's work as light inline rows, the way Claude shows it: a dot for the
// state, the verb and its argument, and the detail behind a left rule when the
// row is opened. Only a permission request and an error stay cards.

const DOT: Record<ToolState, string> = {
  running: "bg-muted-fg motion-safe:animate-pulse",
  completed: "bg-emerald-500",
  failed: "bg-red-500",
};

// The state as a dot; StatusText says it to a screen reader after the row's
// label, so the state is never colour alone.
export function StatusDot({ state }: { state: ToolState }) {
  return <span data-status-dot aria-hidden="true" className={`size-1.5 shrink-0 rounded-full ${DOT[state]}`} />;
}
export function StatusText({ state }: { state: ToolState }) {
  const t = useT();
  return <span className="sr-only">{t(`chat.tool.status.${state}`)}</span>;
}

// The classes of a row's toggle and of what it opens, shared with ToolRun.
const rowBase = "flex w-full min-w-0 items-center gap-2 rounded py-0.5 text-left text-[13px] text-muted-fg";
export const rowClass = `${rowBase} hover:text-fg focus-visible:outline-none focus-visible:ring-1 focus-visible:ring-accent`;
export const detailClass = "mt-1 mb-1.5 ml-[2px] border-l border-line pl-3";

// One tool call: the dot, the verb, the argument (monospace when it is a path
// or a command). One with output or a diff is a button that opens it below;
// one with a diff starts open, as the boxed card did.
export function ToolRow({ item }: { item: Extract<Item, { kind: "tool" }> }) {
  useT(); // the verb is translated: re-render when the language changes
  const { verb, arg, mono } = toolLabel(item);
  const hasDiff = item.body.some((b) => b.type === "diff");
  const [choice, setChoice] = useState<boolean | undefined>();
  const open = choice ?? hasDiff;
  const id = useId();
  const state = toolState(item.status);
  const label = (
    <>
      <StatusDot state={state} />
      {/* the spaces are for a screen reader; flex layout drops them */}
      {verb && <span className="shrink-0 font-medium text-fg/90">{verb}</span>}{" "}
      <span className={`min-w-0 truncate ${mono ? "font-mono text-xs" : ""}`}>{arg}</span>{" "}
      <StatusText state={state} />
    </>
  );
  if (!item.body.length)
    return (
      <div title={item.title} className={rowBase}>
        {label}
      </div>
    );
  return (
    <div>
      <button type="button" title={item.title} aria-expanded={open} aria-controls={id} onClick={() => setChoice(!open)} className={`group ${rowClass}`}>
        {label}
        <ChevronRight aria-hidden="true" className={`size-3 shrink-0 opacity-60 transition-transform group-hover:opacity-100 ${open ? "rotate-90" : ""}`} />
      </button>
      {open && (
        <div id={id} className={`${detailClass} space-y-2`}>
          {item.body.map((b, i) =>
            b.type === "diff" ? <Diff key={i} {...b} /> : <pre key={i} className="max-h-64 overflow-auto font-mono text-2xs whitespace-pre-wrap text-fg/80">{b.text}</pre>,
          )}
        </div>
      )}
    </div>
  );
}

// The plan as a todo list with no box: an open circle to do, the entry being
// worked on highlighted, a done one checked and struck through.
export function PlanList({ entries }: { entries: { content: string; status: string }[] }) {
  const t = useT();
  return (
    <ol className="space-y-1 text-[13px]">
      {entries.map((e, i) => {
        const state = e.status === "completed" ? "completed" : e.status === "in_progress" ? "in_progress" : "pending";
        return (
          <li
            key={i}
            className={`flex items-start gap-2 wrap-anywhere ${state === "completed" ? "text-muted-fg line-through" : state === "in_progress" ? "font-medium text-fg" : "text-fg/80"}`}
          >
            {state === "completed" ? (
              <CircleCheck aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-emerald-500" />
            ) : state === "in_progress" ? (
              <CircleDot aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-yellow-500" />
            ) : (
              <Circle aria-hidden="true" className="mt-0.5 size-3.5 shrink-0 text-muted-fg" />
            )}
            <span className="sr-only">{t(`chat.plan.status.${state}`)}</span>
            {e.content}
          </li>
        );
      })}
    </ol>
  );
}

export function Diff({ path, oldText, newText }: { path: string; oldText: string; newText: string }) {
  const lines = hunks(lineDiff(oldText, newText));
  return (
    <div className="overflow-hidden rounded-md border border-line">
      <div className="truncate bg-muted/60 px-2 py-1 font-mono text-2xs text-muted-fg" title={path}>{path}</div>
      <pre className="max-h-80 overflow-auto font-mono text-2xs leading-5">
        {lines.map((l, i) =>
          l === null ? (
            <div key={i} className="px-2 text-muted-fg/60">⋯</div>
          ) : (
            <div key={i} className={`px-2 ${l.op === "+" ? "bg-emerald-500/10 text-emerald-300" : l.op === "-" ? "bg-red-500/10 text-red-300" : "text-fg/60"}`}>
              {l.op} {l.text}
            </div>
          ),
        )}
      </pre>
    </div>
  );
}
