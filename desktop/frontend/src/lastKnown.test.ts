import { describe, expect, it } from "vitest";
import { LAST_KNOWN_KEY, LAST_KNOWN_MAX, readLastKnown, saveLastKnown } from "./lastKnown";
import type { ProjectEntry, SidebarModel, SidebarRow } from "./sidebarModel";

function fakeStorage(init: Record<string, string> = {}, throwOnSet = false): Storage & { data: Map<string, string> } {
  const data = new Map(Object.entries(init));
  return {
    data,
    get length() {
      return data.size;
    },
    clear: () => data.clear(),
    getItem: (k: string) => data.get(k) ?? null,
    key: (i: number) => [...data.keys()][i] ?? null,
    removeItem: (k: string) => void data.delete(k),
    setItem: (k: string, v: string) => {
      if (throwOnSet) throw new DOMException("full", "QuotaExceededError");
      data.set(k, v);
    },
  };
}

const row = (key: string, kind: SidebarRow["kind"], pad = ""): SidebarRow => ({ key, kind, root: key, projectRoot: "/p", branch: pad, repo: true, agents: [], prs: [], lastAt: "", idle: false });

function project(root: string, worktrees: number, hidden: number, pad = ""): ProjectEntry {
  return {
    root,
    name: root,
    host: "local",
    orch: true,
    warning: null,
    avatar: { initials: "P", hue: 1 },
    checkout: row(`checkout:${root}`, "checkout"),
    worktrees: Array.from({ length: worktrees }, (_, i) => row(`wt:${root}:${i}`, "worktree", pad)),
    hidden: Array.from({ length: hidden }, (_, i) => row(`hid:${root}:${i}`, "worktree", pad)),
    showHint: false,
    conversations: [],
    prState: "ok",
  };
}

const model = (...projects: ProjectEntry[]): SidebarModel => ({ groups: [{ host: "local", label: "This Mac", projects, stale: false }] });

describe("lastKnown", () => {
  it("reads back what it saved, with its savedAt", () => {
    const s = fakeStorage();
    const m = model(project("/a", 2, 1));
    saveLastKnown(s, m, Date.UTC(2026, 0, 2, 3, 4, 5));
    const got = readLastKnown(s);
    expect(got?.savedAt).toBe("2026-01-02T03:04:05.000Z");
    expect(got?.model).toEqual(m);
  });

  it.each([
    ["a missing key", {}],
    ["broken JSON", { [LAST_KNOWN_KEY]: "{" }],
    ["null", { [LAST_KNOWN_KEY]: "null" }],
    ["a value without savedAt or groups", { [LAST_KNOWN_KEY]: '{"model":{}}' }],
    ["groups that are not an array", { [LAST_KNOWN_KEY]: '{"savedAt":"x","model":{"groups":{}}}' }],
    ["a wrong version key", { "orch.sidebar.lastKnown.v0": '{"savedAt":"x","model":{"groups":[]}}' }],
  ])("reads %s as null", (_n, init) => {
    expect(readLastKnown(fakeStorage(init))).toBeNull();
  });

  it("reads a null storage as null and saves nothing into it", () => {
    expect(readLastKnown(null)).toBeNull();
    expect(() => saveLastKnown(null, model(), 0)).not.toThrow();
  });

  it("trims hidden rows first, of the biggest project, until it fits", () => {
    const pad = "x".repeat(2000);
    const big = project("/big", 10, 300, pad);
    const small = project("/small", 5, 5, pad);
    const s = fakeStorage();
    saveLastKnown(s, model(small, big), 0);
    const raw = s.getItem(LAST_KNOWN_KEY) as string;
    expect(new TextEncoder().encode(raw).length).toBeLessThanOrEqual(LAST_KNOWN_MAX);
    const got = readLastKnown(s)?.model.groups[0].projects ?? [];
    const [gs, gb] = [got.find((p) => p.root === "/small"), got.find((p) => p.root === "/big")];
    expect(gb?.hidden).toEqual([]);
    expect(gb?.worktrees).toHaveLength(10); // hidden rows alone were enough
    expect(gs?.hidden).toHaveLength(5);
    expect(gs?.worktrees).toHaveLength(5);
  });

  it("then drops worktree rows when the hidden ones were not enough", () => {
    const pad = "x".repeat(2000);
    const s = fakeStorage();
    saveLastKnown(s, model(project("/a", 400, 5, pad)), 0);
    const p = readLastKnown(s)?.model.groups[0].projects[0];
    expect(p?.hidden).toEqual([]);
    expect(p?.worktrees).toEqual([]);
    expect(p?.checkout.key).toBe("checkout:/a");
  });

  it("writes nothing, and keeps the previous value, when it cannot fit", () => {
    const s = fakeStorage();
    saveLastKnown(s, model(project("/a", 1, 0)), 0);
    const before = s.getItem(LAST_KNOWN_KEY);
    const huge = project("/b", 0, 0);
    huge.name = "y".repeat(LAST_KNOWN_MAX + 1);
    saveLastKnown(s, model(huge), 1000);
    expect(s.getItem(LAST_KNOWN_KEY)).toBe(before);
  });

  it("swallows a throwing setItem", () => {
    expect(() => saveLastKnown(fakeStorage({}, true), model(project("/a", 1, 1)), 0)).not.toThrow();
  });
});
