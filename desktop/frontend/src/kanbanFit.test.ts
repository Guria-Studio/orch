import { describe, expect, it } from "vitest";
import type { TaskStatus } from "./api";
import { COLUMNS } from "./board";
import { fitColumns } from "./kanbanFit";
import type { Fold } from "./viewFold";

// The widths are the board's own, in the app's window: 1440, 1280 and 1100 with
// both side panels at their default 280px, and the 900px minimum.
const columns = (counts: number[], choices: Partial<Record<TaskStatus, Fold>> = {}) =>
  COLUMNS.map(({ status }, i) => ({ status, count: counts[i], choice: choices[status] }));
// backlog, todo, in-progress, blocked, done
const everyOne: Partial<Record<TaskStatus, Fold>> = { backlog: "open", todo: "open", "in-progress": "open", blocked: "open", done: "open" };
const busy = [4, 26, 2, 1, 11];
const noBacklog = [0, 26, 2, 1, 11];

describe("fitColumns", () => {
  it.each<[string, number, number[], Partial<Record<TaskStatus, Fold>>, TaskStatus[]]>([
    ["room for all five", 1096, busy, {}, []],
    ["an unmeasured board folds only the empty ones", 0, noBacklog, {}, ["backlog"]],
    ["empty ones first", 831, noBacklog, {}, ["backlog"]],
    ["then done", 831, busy, {}, ["done"]],
    ["1280, both panels", 671, noBacklog, {}, ["backlog", "done"]],
    ["1280 with a backlog: done, then backlog", 671, busy, {}, ["backlog", "done"]],
    ["1100, both panels: the two where a person is needed stay", 491, busy, {}, ["backlog", "todo", "done"]],
    ["900, both panels: blocked stays last", 291, busy, {}, ["backlog", "todo", "in-progress", "done"]],
    ["the last open one stays however narrow", 100, busy, {}, ["backlog", "todo", "in-progress", "done"]],
    ["opened by hand with no room: another folds", 491, busy, { done: "open" }, ["backlog", "todo", "in-progress"]],
    ["opened by hand wins over every automatic one", 291, busy, { todo: "open" }, ["backlog", "in-progress", "blocked", "done"]],
    ["opened by hand beyond any room: the same order", 491, busy, everyOne, ["backlog", "todo", "done"]],
    ["opened by hand at the minimum window: one, the last to give way", 291, busy, everyOne, ["backlog", "todo", "in-progress", "done"]],
    ["two opened by hand that fit narrower than the minimum both stay", 430, busy, { todo: "open", done: "open" }, ["backlog", "in-progress", "blocked"]],
    ["folded by hand stays folded with room", 1096, busy, { todo: "folded" }, ["todo"]],
    ["folding one by hand gives its room back", 720, busy, { todo: "folded" }, ["todo"]],
    ["an empty one opened by hand takes a place", 491, noBacklog, { backlog: "open" }, ["todo", "in-progress", "done"]],
  ])("%s", (_name, width, counts, choices, folded) => {
    expect([...fitColumns(width, columns(counts, choices))].sort()).toEqual([...folded].sort());
  });

  it("never folds the one the person asked for last to make room", () => {
    expect([...fitColumns(291, columns(busy, everyOne), "done")].sort()).toEqual(["backlog", "blocked", "in-progress", "todo"]);
  });

  // Every size the window allows with the panels at their defaults: what the
  // open ones are given never adds up to more than the board.
  it("never asks for more than the board has, without a person's choice", () => {
    for (let width = 291; width <= 1400; width++) {
      const folded = fitColumns(width, columns(busy)).size;
      const open = 5 - folded;
      const need = 16 + 4 * 6 + folded * 32 + (open > 1 ? open * 160 : 0);
      expect(need).toBeLessThanOrEqual(width);
    }
  });
});

// A done task whose PR's checks still run is not finished.
describe("a column with a card waiting for its checks", () => {
  const cols = (waiting: boolean) => (["backlog", "todo", "in-progress", "blocked", "done"] as const).map((status) => ({ status, count: status === "in-progress" ? 0 : 1, waiting: waiting && status === "done" }));

  it("does not give way while a column nobody waits on can", () => {
    expect([...fitColumns(560, cols(false))]).toContain("done");
    const folded = fitColumns(560, cols(true));
    expect([...folded]).not.toContain("done");
    expect([...folded]).not.toContain("blocked");
  });

  it("stays folded when the person folded it", () => {
    const chosen = cols(true).map((c) => (c.status === "done" ? { ...c, choice: "folded" as const } : c));
    expect([...fitColumns(1200, chosen)]).toContain("done");
  });
});
