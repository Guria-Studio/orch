import { afterEach, describe, expect, it, vi } from "vitest";
import {
  anchor, anchorId, cancelBox, cut, draftsKey, getDrafts, openBox, removeEntry, saveBox, sendComments, staleIds, typeInBox,
  MAX_CODE, MAX_COMMENTS, MAX_TEXT, savedCount,
} from "./taskComments";
import { parsePatch } from "./taskDiff";

const project = { project_id: "app" };
const url = "/p/app/api/task/T1";
const lines = parsePatch("@@ -1,3 +1,3 @@\n keep\n-old\n+new\n last\n")[0].lines;
let n = 0;
const fresh = () => draftsKey(project, `T${++n}`);
const draft = (key: string, i: number, text: string) => {
  const a = anchor("a.ts", lines[i])!;
  openBox(key, a);
  typeInBox(key, anchorId(a), text);
  saveBox(key, anchorId(a));
  return a;
};
const answer = (status: number, body: unknown) => {
  const fetch = vi.fn((_url: string, _init: RequestInit) => Promise.resolve({ ok: status < 300, status, text: () => Promise.resolve(JSON.stringify(body)) }));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};
afterEach(() => vi.unstubAllGlobals());

describe("the line and side of each row", () => {
  it("numbers a removed row on the old side and the others on the new one", () => {
    expect(lines.map((l) => anchor("a.ts", l))).toEqual([
      { path: "a.ts", side: "new", line: 1, code: "keep" },
      { path: "a.ts", side: "old", line: 2, code: "old" },
      { path: "a.ts", side: "new", line: 2, code: "new" },
      { path: "a.ts", side: "new", line: 3, code: "last" },
    ]);
    expect(anchor("a.ts", { kind: "meta", oldNo: 0, newNo: 0, text: "\\ No newline" })).toBeNull();
  });

  it("cuts the quoted line at 200 characters, none of them broken", () => {
    const a = anchor("a.ts", { kind: "add", oldNo: 0, newNo: 1, text: "x".repeat(MAX_CODE - 1) + "😀tail\r" })!;
    expect(a.code).toBe("x".repeat(MAX_CODE - 1) + "😀");
    expect(cut("ab😀c", 3)).toBe("ab😀");
  });
});

describe("drafts", () => {
  it("are kept per task", () => {
    const one = fresh();
    const two = fresh();
    draft(one, 0, "first");
    expect(getDrafts(two).entries).toEqual([]);
    expect(getDrafts(one).entries.map((e) => e.text)).toEqual(["first"]);
    expect(draftsKey({ project_id: "app", server: "s" }, "T1")).not.toBe(draftsKey(project, "T1"));
  });

  it("keep what is being typed, and cancel returns to what was saved", () => {
    const key = fresh();
    const a = anchor("a.ts", lines[0])!;
    openBox(key, a);
    typeInBox(key, anchorId(a), "half");
    openBox(key, a);
    expect(getDrafts(key).entries[0].typing).toBe("half");
    cancelBox(key, anchorId(a));
    expect(getDrafts(key).entries).toEqual([]);
    draft(key, 0, " saved ");
    openBox(key, a);
    typeInBox(key, anchorId(a), "changed");
    cancelBox(key, anchorId(a));
    expect(getDrafts(key).entries[0]).toMatchObject({ text: "saved" });
    removeEntry(key, anchorId(a));
    expect(getDrafts(key).entries).toEqual([]);
  });

  it("hold the limits: 1,000 characters each and 30 comments", () => {
    const key = fresh();
    draft(key, 0, "é".repeat(MAX_TEXT + 5));
    expect(getDrafts(key).entries[0].text).toHaveLength(MAX_TEXT);
    for (let i = 0; i < MAX_COMMENTS + 3; i++) {
      const a = { path: "b.ts", side: "new" as const, line: i + 1, code: "c" };
      openBox(key, a);
      typeInBox(key, anchorId(a), "t");
      saveBox(key, anchorId(a));
    }
    expect(savedCount(getDrafts(key).entries)).toBe(MAX_COMMENTS);
  });

  it("say which lines the diff no longer has as they were", () => {
    const key = fresh();
    draft(key, 2, "why");
    const [e] = getDrafts(key).entries;
    const file = (patch: string) => [{ path: "a.ts", additions: 1, deletions: 1, patch }];
    expect(staleIds(file("@@ -1,3 +1,3 @@\n keep\n-old\n+new\n last\n"), [e]).size).toBe(0);
    expect(staleIds(file("@@ -1,3 +1,3 @@\n keep\n-old\n+other\n last\n"), [e]).has(e.id)).toBe(true);
    expect(staleIds([], [e]).has(e.id)).toBe(true);
  });
});

describe("sending", () => {
  it("posts the saved drafts and drops them, keeping a box still open", async () => {
    const key = fresh();
    draft(key, 1, "why removed?");
    const open = anchor("a.ts", lines[3])!;
    openBox(key, open);
    typeInBox(key, anchorId(open), "not yet");
    const fetch = answer(200, { message: "1 comment(s) sent" });
    await expect(sendComments(key, url)).resolves.toEqual({ message: "1 comment(s) sent" });
    expect(fetch.mock.calls[0][0]).toBe(`${url}/comments`);
    expect(JSON.parse(String(fetch.mock.calls[0][1].body))).toEqual({ comments: [{ path: "a.ts", line: 2, side: "old", code: "old", text: "why removed?" }], client: "desktop" });
    expect(getDrafts(key).entries.map((e) => e.typing)).toEqual(["not yet"]);
  });

  it.each([
    [409, "T1 is running: stop it first", { old: false, detail: "T1 is running: stop it first" }],
    [400, "the comments were not sent: comment 1 holds a token", { old: false, detail: "comment 1 holds a token" }],
    [404, "task not found: T1", { old: false, detail: "task not found: T1" }],
    [404, "not found", { old: true, detail: "not found" }],
  ])("keeps the drafts on a %i (%s)", async (status, detail, error) => {
    const key = fresh();
    draft(key, 0, "keep me");
    answer(status, { detail });
    await expect(sendComments(key, url)).resolves.toBeNull();
    expect(getDrafts(key)).toMatchObject({ error, sending: false });
    expect(getDrafts(key).entries.map((e) => e.text)).toEqual(["keep me"]);
  });

  it("keeps the drafts when the server cannot be reached", async () => {
    const key = fresh();
    draft(key, 0, "keep me");
    vi.stubGlobal("fetch", vi.fn(() => Promise.reject(new Error("offline"))));
    await expect(sendComments(key, url)).resolves.toBeNull();
    expect(getDrafts(key).error).toEqual({ old: false, detail: "offline" });
    expect(getDrafts(key).entries).toHaveLength(1);
  });
});
