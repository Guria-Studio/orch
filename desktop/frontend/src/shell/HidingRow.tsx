import { useT } from "../i18n";

// The "Hiding N worktrees" row under a project's worktrees (docs/arch/005 C12):
// › shows the hidden rows, × dismisses the hint until the set changes (D6).
export function HidingRow({ projectRoot, count, onExpand, onDismiss }: { projectRoot: string; count: number; onExpand: () => void; onDismiss: () => void }) {
  const t = useT();
  const show = t("hiding.show", { count });
  const dismiss = t("hiding.dismiss");
  return (
    <div data-row={`hiding:${projectRoot}`} tabIndex={-1} className="flex h-6 items-center gap-1 pl-8 text-2xs text-muted-fg">
      <span className="flex-1 truncate">{t("hiding.label", { count })}</span>
      <button type="button" tabIndex={-1} data-testid="hiding-expand" aria-label={show} title={show} onClick={onExpand} className="rounded px-1 hover:text-fg">
        ›
      </button>
      <button type="button" tabIndex={-1} data-testid="hiding-dismiss" aria-label={dismiss} title={dismiss} onClick={onDismiss} className="rounded px-1 hover:text-fg">
        ×
      </button>
    </div>
  );
}
