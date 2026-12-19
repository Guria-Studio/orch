// The "Hiding N" row under a project's worktrees (docs/arch/005 C12). Bare:
// F14.3 gives it its copy and accessible names.
export function HidingRow({ projectRoot, count, onExpand, onDismiss }: { projectRoot: string; count: number; onExpand: () => void; onDismiss: () => void }) {
  return (
    <div data-row={`hiding:${projectRoot}`} tabIndex={-1} className="flex h-6 items-center gap-1 pl-8 text-2xs text-muted-fg">
      <span className="tabular-nums">{count}</span>
      <button type="button" tabIndex={-1} data-testid="hiding-expand" onClick={onExpand} className="rounded px-1 hover:text-fg">
        +
      </button>
      <button type="button" tabIndex={-1} data-testid="hiding-dismiss" onClick={onDismiss} className="rounded px-1 hover:text-fg">
        ×
      </button>
    </div>
  );
}
