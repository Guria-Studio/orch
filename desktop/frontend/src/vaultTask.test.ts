import { describe, expect, it } from "vitest";
import { notePrompt, resolveTaskLink, taskLabels } from "./vaultTask";

describe("taskLabels", () => {
  it("takes the spec file's name without directory, extension or fragment, then the title", () => {
    expect(taskLabels("specs/f3-login-flow.md#task-3", "Add the login flow")).toEqual(["f3-login-flow", "f3 login flow", "Add the login flow"]);
  });
  it("skips what is empty or repeated", () => {
    expect(taskLabels("", "Title")).toEqual(["Title"]);
    expect(taskLabels(undefined, "  ")).toEqual([]);
    expect(taskLabels("Title.md", "Title")).toEqual(["Title"]);
    expect(taskLabels("#only-fragment", "T")).toEqual(["T"]);
  });
  it("handles a Windows path and no extension", () => {
    expect(taskLabels("specs\\plain", "T")).toEqual(["plain", "T"]);
  });
});

describe("resolveTaskLink", () => {
  const matcher = (table: Record<string, string[]>) => async (l: string) => table[l] ?? [];
  it("links to the note when the first label that matches anything matches exactly one", async () => {
    const r = await resolveTaskLink(["a", "b"], "Task title", matcher({ b: ["id/b"] }));
    expect(r).toEqual({ kind: "note", id: "id/b" });
  });
  it("falls back to a search with the title when nothing matches or several do", async () => {
    expect(await resolveTaskLink(["a"], "Task title", matcher({}))).toEqual({ kind: "search", query: "Task title" });
    expect(await resolveTaskLink(["a", "b"], "Task title", matcher({ a: ["1", "2"], b: ["3"] }))).toEqual({ kind: "search", query: "Task title" });
  });
  it("swallows a failing lookup", async () => {
    const r = await resolveTaskLink(["a"], "T", async () => {
      throw new Error("down");
    });
    expect(r).toEqual({ kind: "search", query: "T" });
  });
});

describe("notePrompt", () => {
  const note = { id: "Proj/Modules/Auth", title: "Auth", projeto: "Proj", tipo: "modulo", content: "Line one.\nLine two." };
  it("carries the title, the id and the content, and asks to cite as [[Title]]", () => {
    const p = notePrompt(note);
    expect(p).toContain("Auth");
    expect(p).toContain("Proj/Modules/Auth");
    expect(p).toContain("Line one.\nLine two.");
    expect(p).toContain("[[Title]]");
  });
  it("never exceeds the cap, and says when it cut the note", () => {
    const p = notePrompt({ ...note, content: "x".repeat(50_000) }, 24_000);
    expect(p.length).toBeLessThanOrEqual(24_000);
    expect(p).toContain("cut");
  });
  it("does not say it cut a note that fits", () => {
    expect(notePrompt(note)).not.toContain("cut");
  });
});
