// What the person folded or opened in the tasks view (the board's columns, the
// run's activity feed), kept in localStorage under "orch.tasks.folds" as
// {id: "open" | "folded"}. Only the person's own choices are written: an id
// with none follows its default. A missing or corrupt value reads as no choice
// and a failing storage is ignored: nothing here throws.
import { useState } from "react";

export type Fold = "open" | "folded";

export const FOLDS_KEY = "orch.tasks.folds";

export function readFolds(s: Storage | null): Record<string, Fold> {
  try {
    const v: unknown = JSON.parse(s?.getItem(FOLDS_KEY) ?? "{}");
    if (!v || typeof v !== "object" || Array.isArray(v)) return {};
    return Object.fromEntries(Object.entries(v).filter((e): e is [string, Fold] => e[1] === "open" || e[1] === "folded"));
  } catch {
    return {};
  }
}

export function writeFold(s: Storage | null, id: string, fold: Fold): void {
  try {
    s?.setItem(FOLDS_KEY, JSON.stringify({ ...readFolds(s), [id]: fold }));
  } catch {
    // a full or blocked storage loses the fold, not the window
  }
}

// A column the person never touched is folded while it is empty.
export const columnFolded = (choice: Fold | undefined, count: number): boolean => (choice ? choice === "folded" : count === 0);

const storage = (): Storage | null => {
  try {
    return typeof window === "undefined" ? null : window.localStorage;
  } catch {
    return null;
  }
};

/** The person's choice for id, undefined with none, and how to make one. */
export function useFold(id: string): [Fold | undefined, (fold: Fold) => void] {
  const [choice, setChoice] = useState(() => readFolds(storage())[id]);
  return [
    choice,
    (fold) => {
      setChoice(fold);
      writeFold(storage(), id, fold);
    },
  ];
}

/** The person's choices for several parts at once, read together so one layout can weigh them. */
export function useFolds(ids: readonly string[]): [Partial<Record<string, Fold>>, (id: string, fold: Fold) => void] {
  const [choices, setChoices] = useState(() => {
    const saved = readFolds(storage());
    return Object.fromEntries(ids.map((id) => [id, saved[id]])) as Partial<Record<string, Fold>>;
  });
  const choose = (id: string, fold: Fold) => {
    writeFold(storage(), id, fold);
    setChoices((was) => ({ ...was, [id]: fold }));
  };
  return [choices, choose];
}
