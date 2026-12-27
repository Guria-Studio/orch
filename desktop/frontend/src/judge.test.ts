import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectRef } from "./api";
import { judgeWindow, readStatus, readRunConditions } from "./judge";
import * as parts from "./i18n/parts/judge";

const bound = vi.hoisted(() => ({ Read: vi.fn(), Commands: vi.fn(), Test: vi.fn(), SetOn: vi.fn(), Revoke: vi.fn() }));
vi.mock("../bindings/github.com/Guria-Studio/orch/desktop", () => ({ Judge: bound }));

const project: ProjectRef = { project_id: "app" };
const reply = (status: number, body: unknown) => ({ ok: status < 300, status, json: () => Promise.resolve(body), text: () => Promise.resolve(JSON.stringify(body)) });
const serve = (status: number, body: unknown) => {
  const fetch = vi.fn(() => Promise.resolve(reply(status, body)));
  vi.stubGlobal("fetch", fetch);
  return fetch;
};

afterEach(() => vi.unstubAllGlobals());

describe("the dashboard calls", () => {
  it("reads /api/judge, and takes a 404 as an older orch", async () => {
    const status = { configured: { destination: "" }, agreement: { compared: 0 } };
    const fetch = serve(200, status);
    expect(await readStatus(project)).toEqual(status);
    expect(fetch.mock.calls[0]).toEqual(["/p/app/api/judge"]);
    serve(404, {});
    expect(await readStatus(project)).toBeNull();
    serve(500, { detail: "boom" });
    await expect(readStatus(project)).rejects.toThrow("500");
  });

  it("reads the two settings the judge needs", async () => {
    const effective = (verify: string, worktree: string) => serve(200, { sections: [{ name: "verify", entries: [{ key: "verify.enabled", value: verify }] }, { name: "dispatch", entries: [{ key: "dispatch.worktree_mode", value: worktree }] }] });
    effective("false", "true");
    expect(await readRunConditions(project)).toEqual({ verify: false, worktree: true });
    effective("true", "false");
    expect(await readRunConditions(project)).toEqual({ verify: true, worktree: false });
    serve(200, { sections: [] });
    expect(await readRunConditions(project)).toEqual({ verify: null, worktree: null });
    serve(500, {});
    expect(await readRunConditions(project)).toEqual({ verify: null, worktree: null });
  });

});

describe("the window's calls", () => {
  it("are the bound ones, with Go's empty lists read as empty", async () => {
    bound.Read.mockResolvedValue({ server: false, keys: null, destinations: [{ id: "own", models: null }] });
    expect(await judgeWindow.read("/work/app")).toMatchObject({ keys: {}, destinations: [{ id: "own", models: [] }] });
    bound.Test.mockResolvedValue({ answers: null, failure: "no key" });
    expect(await judgeWindow.test("/work/app", "own", "m", "http://localhost:8000")).toEqual({ answers: [], failure: "no key" });
    bound.Commands.mockResolvedValue(null);
    expect(await judgeWindow.commands("remote://a/p", "own", "m", "")).toEqual([]);
    bound.SetOn.mockResolvedValue({ keys: {}, destinations: null });
    await judgeWindow.setOn("/work/app", false);
    expect(bound.SetOn).toHaveBeenCalledWith("/work/app", false);
    bound.Revoke.mockResolvedValue({ keys: {}, destinations: [] });
    await judgeWindow.revoke("/work/app");
    expect(bound.Revoke).toHaveBeenCalledWith("/work/app");
  });
});

describe("the messages", () => {
  const holes = (s: string) => (s.match(/\{\w+\}/g) ?? []).sort();
  it.each([["es", parts.es], ["pt", parts.pt]])("%s has every key, its placeholders, and nothing empty", (_, dict: Record<string, string>) => {
    const en: Record<string, string> = parts.en;
    expect(Object.keys(dict).sort()).toEqual(Object.keys(en).sort());
    for (const key of Object.keys(en)) {
      expect([key, holes(dict[key])]).toEqual([key, holes(en[key])]);
      expect([key, dict[key].trim() !== ""]).toEqual([key, true]);
    }
  });
});
