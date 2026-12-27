import { afterEach, describe, expect, it, vi } from "vitest";
import type { ProjectRef } from "./api";
import { readStatus, readVerifyOn, saveChoice } from "./judge";
import * as parts from "./i18n/parts/judge";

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

  it("reads whether verify is on", async () => {
    serve(200, { sections: [{ name: "verify", entries: [{ key: "verify.enabled", value: "false" }] }] });
    expect(await readVerifyOn(project)).toBe(false);
    serve(200, { sections: [{ name: "verify", entries: [{ key: "verify.enabled", value: "true" }] }] });
    expect(await readVerifyOn(project)).toBe(true);
    serve(500, {});
    expect(await readVerifyOn(project)).toBeNull();
  });

  it("saves only the destination and the model", async () => {
    const fetch = serve(200, {});
    await saveChoice(project, "openrouter", "typesafe/jev-1.16");
    const [url, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
    expect(url).toBe("/p/app/api/config");
    expect(init.method).toBe("PATCH");
    expect(JSON.parse(init.body as string)).toEqual({ set: { "verify.judge.destination": "openrouter", "verify.judge.model": "typesafe/jev-1.16" } });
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
