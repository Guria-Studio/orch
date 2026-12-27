import { useEffect, useId, useRef, useState, type KeyboardEvent } from "react";
import { ChevronRight } from "lucide-react";
import { rowLabelling, useRowIds } from "./layout";

// The controls a SettingsRow holds on its right. Each is named by the row's
// title unless given a label of its own.

export function Switch({ on, label, disabled, onChange }: { on: boolean; label?: string; disabled?: boolean; onChange: (on: boolean) => void }) {
  const ids = useRowIds();
  return (
    <button
      type="button"
      role="switch"
      aria-checked={on}
      disabled={disabled}
      {...rowLabelling(ids, label)}
      onClick={() => onChange(!on)}
      className={`relative h-5 w-9 shrink-0 rounded-full transition-colors outline-none focus-visible:ring-2 focus-visible:ring-accent/60 disabled:opacity-40 ${on ? "bg-accent" : "bg-muted"}`}
    >
      <span className={`absolute top-0.5 left-0.5 size-4 rounded-full bg-white transition-transform ${on ? "translate-x-4" : ""}`} />
    </button>
  );
}

// An input that saves on blur or Enter when it changed; Escape undoes.
export function TextInput({
  value,
  placeholder,
  label,
  type = "text",
  mono,
  list,
  revision,
  onSave,
}: {
  value: string;
  placeholder?: string;
  label?: string;
  type?: "text" | "number";
  mono?: boolean;
  list?: string;
  /** A new one takes the value again, when it is the same as before too. */
  revision?: number;
  onSave: (v: string) => void;
}) {
  const ids = useRowIds();
  const [draft, setDraft] = useState(value);
  // The value wins, except over what is being typed in the focused field.
  const field = useRef<HTMLInputElement>(null);
  const last = useRef(value);
  useEffect(() => {
    const was = last.current;
    last.current = value;
    const typing = document.activeElement === field.current;
    setDraft((d) => (typing && d !== was ? d : value));
  }, [value, revision]);
  return (
    <input
      ref={field}
      value={draft}
      type={type}
      list={list}
      placeholder={placeholder}
      {...rowLabelling(ids, label)}
      min={type === "number" ? 8 : undefined}
      max={type === "number" ? 32 : undefined}
      onChange={(e) => setDraft(e.target.value)}
      onBlur={() => draft.trim() !== value && onSave(draft.trim())}
      onKeyDown={(e) => {
        if (e.key === "Enter") e.currentTarget.blur();
        if (e.key === "Escape") setDraft(value);
      }}
      className={`h-8 w-64 max-w-full rounded-md border border-line-strong bg-bg px-2.5 text-[13px] outline-none select-text placeholder:text-muted-fg/60 focus:border-accent/60 ${mono ? "font-mono text-xs" : ""}`}
    />
  );
}

export type Option<V extends string> = { value: V; label: string; lang?: string };

export function Select<V extends string>({
  value,
  options,
  label,
  lang,
  onChange,
}: {
  value: V;
  options: Option<V>[];
  label?: string;
  lang?: string;
  onChange: (v: V) => void;
}) {
  const ids = useRowIds();
  return (
    <select
      value={value}
      {...rowLabelling(ids, label)}
      lang={lang}
      onChange={(e) => onChange(e.target.value as V)}
      className="h-8 max-w-64 min-w-40 @max-[28rem]/settings:max-w-full @max-[28rem]/settings:min-w-0 cursor-pointer rounded-md border border-line-strong bg-bg px-2 text-[13px] outline-none focus:border-accent/60"
    >
      {options.map((o) => (
        <option key={o.value} value={o.value} lang={o.lang}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

// A few choices side by side: a radiogroup, one radio in the tab order, the
// arrow keys (and Home/End) move the choice and the focus with it.
export function Segmented<V extends string>({ value, options, label, onChange }: { value: V; options: Option<V>[]; label?: string; onChange: (v: V) => void }) {
  const ids = useRowIds();
  const refs = useRef<(HTMLButtonElement | null)[]>([]);
  const current = Math.max(
    0,
    options.findIndex((o) => o.value === value),
  );
  const pick = (i: number) => {
    const n = options.length;
    const next = ((i % n) + n) % n;
    onChange(options[next].value);
    refs.current[next]?.focus();
  };
  const onKeyDown = (e: KeyboardEvent) => {
    const step = { ArrowRight: 1, ArrowDown: 1, ArrowLeft: -1, ArrowUp: -1 }[e.key];
    if (step) pick(current + step);
    else if (e.key === "Home") pick(0);
    else if (e.key === "End") pick(options.length - 1);
    else return;
    e.preventDefault();
  };
  return (
    <div role="radiogroup" {...rowLabelling(ids, label)} className="inline-flex rounded-md border border-line-strong bg-bg p-0.5">
      {options.map((o, i) => {
        const on = o.value === value;
        return (
          <button
            key={o.value}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="radio"
            aria-checked={on}
            tabIndex={i === current ? 0 : -1}
            onClick={() => pick(i)}
            onKeyDown={onKeyDown}
            className={`rounded px-2.5 py-1 text-xs outline-none focus-visible:ring-2 focus-visible:ring-accent/60 ${on ? "bg-sidebar-accent text-fg" : "text-muted-fg hover:text-fg"}`}
          >
            {o.label}
          </button>
        );
      })}
    </div>
  );
}

// The current value and a chevron: opens a sub-view. The whole row is its
// click target (the button stretches over it); its name is the row's title
// and the value.
export function DrillIn({ value, onOpen }: { value?: string; onOpen: () => void }) {
  const ids = useRowIds();
  const valueId = useId();
  return (
    <button
      type="button"
      onClick={onOpen}
      aria-labelledby={[ids.labelId, value ? valueId : ""].filter(Boolean).join(" ") || undefined}
      aria-describedby={ids.hintId}
      className="group flex items-center gap-1.5 rounded-md text-xs text-muted-fg outline-none after:absolute after:inset-0 after:rounded-[inherit] hover:text-fg focus-visible:after:ring-2 focus-visible:after:ring-accent/60"
    >
      {value && <span id={valueId}>{value}</span>}
      <ChevronRight aria-hidden="true" className="size-4" strokeWidth={1.75} />
    </button>
  );
}
