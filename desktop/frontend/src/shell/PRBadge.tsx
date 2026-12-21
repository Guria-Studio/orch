import { CircleSlash, GitPullRequest } from "lucide-react";
import { useRef, useState } from "react";
import { Browser } from "../../bindings/github.com/Guria-Studio/orch/desktop";
import { useT } from "../i18n";
import type { RowPR } from "../sidebarModel";
import { toastError } from "../toasts";
import { ContextMenu } from "./ContextMenu";

// The states that say why a row has no pull request info; `ok` with none and
// `pending` show nothing.
const NOTE_STATES = new Set(["off", "no_cli", "no_auth", "unsupported", "error"]);

/** Whether PRBadge draws anything, so a row can skip mounting it (NFR-2: most rows have neither PRs nor a note). */
export const hasPRBadge = (prs: RowPR[], state?: string) => prs.length > 0 || (state !== undefined && NOTE_STATES.has(state));

// A row's open pull requests: an icon and the count as one button (one PR opens
// its page, several open a menu), or, with none, a muted note saying why the
// forge could not be read (docs/arch/005 C12).
export function PRBadge({ prs, state, detail }: { prs: RowPR[]; state?: string; detail?: string }) {
  const t = useT();
  const btn = useRef<HTMLButtonElement>(null);
  const [menu, setMenu] = useState<{ x: number; y: number } | null>(null);

  const open = (url: string) => Browser.OpenExternal(url).catch((e) => toastError(e));

  if (prs.length === 0) {
    if (!state || !NOTE_STATES.has(state)) return null;
    const why = t(`rows.pr.${state}` as "rows.pr.off", { detail: detail ?? "" }).trim();
    return (
      <span role="img" aria-label={why} title={why} className="flex shrink-0 items-center px-0.5 text-muted-fg/60">
        <CircleSlash className="size-3" strokeWidth={1.75} aria-hidden />
      </span>
    );
  }

  const click = () => {
    if (prs.length === 1) return void open(prs[0].url);
    const r = btn.current?.getBoundingClientRect();
    setMenu({ x: r?.left ?? 0, y: r?.bottom ?? 0 });
  };

  const label = t("rows.pr.count", { count: prs.length });
  return (
    <>
      <button
        ref={btn}
        type="button"
        aria-label={label}
        title={label}
        aria-haspopup={prs.length > 1 ? "menu" : undefined}
        onClick={click}
        className="flex shrink-0 items-center gap-0.5 rounded px-0.5 text-[10px] tabular-nums text-muted-fg hover:text-fg"
      >
        <GitPullRequest className="size-3" strokeWidth={1.75} aria-hidden />
        {prs.length}
      </button>
      {menu && (
        <div role="group" aria-label={t("rows.pr.menu")}>
          <ContextMenu
            at={menu}
            items={prs.map((p) => ({ kind: "item" as const, id: String(p.number), label: `#${p.number} ${p.title}` }))}
            onPick={(id) => {
              const p = prs.find((x) => String(x.number) === id);
              setMenu(null);
              if (p) void open(p.url);
            }}
            onClose={() => setMenu(null)}
          />
        </div>
      )}
    </>
  );
}
