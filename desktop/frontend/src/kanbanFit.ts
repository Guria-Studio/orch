import type { TaskStatus } from "./api";
import { columnFolded, type Fold } from "./viewFold";

export type FitColumn = { status: TaskStatus; count: number; choice?: Fold };

// The board's sizes in px, as Kanban's classes draw them: an open column's
// readable minimum (columns share the room, so this is not a CSS min-width), a
// folded strip (w-8), the space between (gap-1.5) and around (p-2).
const OPEN_MIN = 160;
// An open column the person asked for is kept narrower than that, down to what
// a card still fits in.
const OPEN_FLOOR = 144;
const STRIP = 32;
const GAP = 6;
const PADDING = 16;

// What folds first when the open columns do not fit: finished work, then what
// has not started. Running and blocked are where a person is needed.
const GIVES_WAY: TaskStatus[] = ["done", "backlog", "todo", "in-progress", "blocked"];

/**
 * Which of the board's columns show as a strip at this width (0: not measured).
 * An empty column folds unless the person opened it; one they folded stays so.
 * Past that, the columns nobody chose fold in GIVES_WAY order until the open
 * ones have OPEN_MIN each. The ones opened by hand stay while each has
 * OPEN_FLOOR, then fold in the same order, `last` (the one asked for last) the
 * last of all. One stays open. Nothing here is saved: with room again, what
 * folded opens again.
 */
export function fitColumns(width: number, columns: readonly FitColumn[], last?: TaskStatus): Set<TaskStatus> {
  const folded = new Set(columns.filter((c) => columnFolded(c.choice, c.count)).map((c) => c.status));
  if (width <= 0) return folded;
  const short = (min: number) => {
    const open = columns.length - folded.size;
    return open > 1 && PADDING + GAP * (columns.length - 1) + STRIP * folded.size + min * open > width;
  };
  const fold = (min: number, which: (c: FitColumn) => boolean, order: TaskStatus[]) => {
    for (const status of order) {
      if (short(min) && columns.some((c) => c.status === status && which(c))) folded.add(status);
    }
  };
  fold(OPEN_MIN, (c) => !c.choice, GIVES_WAY);
  fold(OPEN_FLOOR, (c) => c.choice === "open", [...GIVES_WAY.filter((s) => s !== last), ...(last ? [last] : [])]);
  return folded;
}
