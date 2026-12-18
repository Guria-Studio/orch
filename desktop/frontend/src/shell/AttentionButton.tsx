import type { AttentionItem } from "../attention";

// Stub (F12.3 fills it): nothing without items, else one plain button with the count.
export function AttentionButton({ items, onOpenTask }: { items: AttentionItem[]; onOpenTask: (projectBase: string, taskId: string) => void }) {
  if (items.length === 0) return null;
  const first = items[0];
  return (
    <button type="button" onClick={() => onOpenTask(first.projectBase, first.taskId)}>
      {items.length}
    </button>
  );
}
