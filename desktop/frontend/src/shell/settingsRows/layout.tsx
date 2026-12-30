import { createContext, useContext, useId, type ReactNode } from "react";

// (The folder is settingsRows, not settings: on a case-insensitive disk
// "./settings" would resolve to Settings.tsx.)
//
// The settings pattern, after Orca's: a page is a title and a hint, then
// groups; a group is a small subheading over a bordered card whose rows are
// split by hairlines; a row is its title (and hint) on the left and one
// control on the right. The row's title labels that control: the controls
// in ./controls read the ids from RowContext.

type RowIds = { labelId?: string; hintId?: string };
const RowContext = createContext<RowIds>({});

/** The ids a control inside a SettingsRow is labelled and described by. */
export function useRowIds(): RowIds {
  return useContext(RowContext);
}

/** aria-label when the control names itself, else the row's title. */
export function rowLabelling(ids: RowIds, label?: string) {
  return {
    "aria-label": label,
    "aria-labelledby": label ? undefined : ids.labelId,
    "aria-describedby": ids.hintId,
  };
}

export function SettingsPage({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section className="space-y-8">
      <header>
        <h2 className="text-lg font-semibold tracking-tight">{title}</h2>
        {hint && <p className="mt-0.5 text-sm text-muted-fg">{hint}</p>}
      </header>
      {children}
    </section>
  );
}

export function SettingsGroup({ title, action, children }: { title?: string; action?: ReactNode; children: ReactNode }) {
  const id = useId();
  return (
    <div className="space-y-2">
      {(title || action) && (
        <div className="flex flex-wrap items-center gap-2 px-0.5">
          {title && (
            <h3 id={id} className="flex-1 text-[13px] font-semibold text-fg/90">
              {title}
            </h3>
          )}
          {action}
        </div>
      )}
      <div role="group" aria-labelledby={title ? id : undefined} className="divide-y divide-line rounded-lg border border-line-strong/70 bg-card/50">
        {children}
      </div>
    </div>
  );
}

export function SettingsRow({
  title,
  hint,
  icon,
  badge,
  stacked,
  children,
}: {
  title: ReactNode;
  hint?: ReactNode;
  /** A lucide icon (or any small node), shown in a tile before the title. */
  icon?: ReactNode;
  /** A StatusBadge (or a line of them) under the hint. */
  badge?: ReactNode;
  /** The control goes under the title and takes the row's width: an address, say. */
  stacked?: boolean;
  /** The one control on the right. */
  children?: ReactNode;
}) {
  const labelId = useId();
  const hintId = useId();
  return (
    <RowContext.Provider value={{ labelId, hintId: hint ? hintId : undefined }}>
      <div className={`relative flex gap-3 px-4 py-3 @max-[28rem]/settings:flex-col @max-[28rem]/settings:items-stretch ${stacked ? "flex-col items-stretch [&_input]:w-full" : "items-center"}`}>
        {icon && (
          <div aria-hidden="true" className="flex size-8 shrink-0 items-center justify-center rounded-md border border-line-strong bg-muted/50 text-muted-fg [&_svg]:size-4">
            {icon}
          </div>
        )}
        <div className="min-w-0 flex-1">
          <div id={labelId} className="text-[13px] font-medium">
            {title}
          </div>
          {hint && (
            <div id={hintId} className="mt-0.5 text-xs text-muted-fg [overflow-wrap:anywhere]">
              {hint}
            </div>
          )}
          {badge && <div className="mt-1.5 flex flex-wrap items-center gap-1.5">{badge}</div>}
        </div>
        {children !== undefined && children !== null && children !== false && <div className={`flex items-center gap-2 @max-[28rem]/settings:min-w-0 @max-[28rem]/settings:shrink @max-[28rem]/settings:flex-wrap ${stacked ? "min-w-0" : "shrink-0"}`}>{children}</div>}
      </div>
    </RowContext.Provider>
  );
}

const TONES = {
  ok: { pill: "border-emerald-500/30 bg-emerald-500/10 text-emerald-300", dot: "bg-emerald-400" },
  warn: { pill: "border-yellow-500/30 bg-yellow-500/10 text-yellow-300", dot: "bg-yellow-400" },
  muted: { pill: "border-line-strong bg-muted/40 text-muted-fg", dot: "bg-muted-fg/60" },
} as const;

/** A small pill with a coloured dot: "Installed", "Not found". */
export function StatusBadge({ tone = "muted", children }: { tone?: keyof typeof TONES; children: ReactNode }) {
  const c = TONES[tone];
  return (
    <span data-tone={tone} className={`inline-flex items-center gap-1.5 rounded-full border px-2 py-px text-2xs font-medium ${c.pill}`}>
      <span aria-hidden="true" className={`size-1.5 rounded-full ${c.dot}`} />
      <span>{children}</span>
    </span>
  );
}
