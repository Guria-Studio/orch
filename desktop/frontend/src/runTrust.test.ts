import { describe, expect, it, vi } from "vitest";
import { decodeRunAsk, withRunTrust, type RunTrustAsk } from "./runTrust";

const list = [
  { key: "verify.commands[0]", command: "make lint" },
  { key: "acp.agents.mine", command: '["./agent","--acp"]' },
];
const params = (over: Record<string, string | undefined> = {}) => ({ folder: "/w/p", hash: "h1", commands: JSON.stringify(list), ...over });
const refusal = (over?: Record<string, string | undefined>) => Object.assign(new Error("nothing was started"), { cause: { code: "run.untrusted_commands", params: params(over) } });

describe("withRunTrust", () => {
  it("a yes allows the hash shown and starts again", async () => {
    const start = vi.fn().mockRejectedValueOnce(refusal()).mockResolvedValueOnce("running");
    const ask = vi.fn().mockResolvedValue(true);
    const trust = vi.fn().mockResolvedValue(undefined);
    await expect(withRunTrust(start, { ask, trust })).resolves.toBe("running");
    expect(ask).toHaveBeenCalledExactlyOnceWith({ folder: "/w/p", hash: "h1", commands: list } satisfies RunTrustAsk);
    expect(trust).toHaveBeenCalledExactlyOnceWith("h1");
    expect(start).toHaveBeenCalledTimes(2);
  });

  it("a no throws the refusal, allows nothing and starts nothing more", async () => {
    const err = refusal();
    const start = vi.fn().mockRejectedValue(err);
    const trust = vi.fn();
    await expect(withRunTrust(start, { ask: vi.fn().mockResolvedValue(false), trust })).rejects.toBe(err);
    expect(trust).not.toHaveBeenCalled();
    expect(start).toHaveBeenCalledTimes(1);
  });

  it("starts nothing when the answer could not be kept", async () => {
    const start = vi.fn().mockRejectedValue(refusal());
    const full = new Error("disk full");
    await expect(withRunTrust(start, { ask: vi.fn().mockResolvedValue(true), trust: vi.fn().mockRejectedValue(full) })).rejects.toBe(full);
    expect(start).toHaveBeenCalledTimes(1);
  });

  it("another refusal, and a plain error, pass through with no question", async () => {
    const going = Object.assign(new Error("a run is going"), { cause: { code: "run.already_running", params: { pid: "42" } } });
    const unknown = Object.assign(new Error("no list"), { cause: { code: "run.commands_unknown", params: { folder: "/w/p", detail: "yaml" } } });
    for (const err of [going, unknown, new Error("boom")]) {
      const ask = vi.fn();
      await expect(withRunTrust(vi.fn().mockRejectedValue(err), { ask, trust: vi.fn() })).rejects.toBe(err);
      expect(ask).not.toHaveBeenCalled();
    }
  });

  // Never a question that hides what it asks: a list the page cannot show
  // whole is the refusal, as thrown.
  it.each([
    ["no commands", { commands: undefined }],
    ["not JSON", { commands: "make lint" }],
    ["not a list", { commands: '{"key":"a","command":"b"}' }],
    ["an empty list", { commands: "[]" }],
    ["an entry that is not one", { commands: '[{"key":"a","command":"b"},null]' }],
    ["a command that is not text", { commands: '[{"key":"a","command":["rm"]}]' }],
    ["an entry with no key", { commands: '[{"key":"","command":"rm"}]' }],
    ["a command left empty", { commands: '[{"key":"verify.commands[0]","command":""}]' }],
    ["no hash", { hash: "" }],
    ["no folder", { folder: undefined }],
  ])("throws the refusal for %s", async (_, over) => {
    const err = refusal(over);
    const ask = vi.fn().mockResolvedValue(true);
    const trust = vi.fn();
    await expect(withRunTrust(vi.fn().mockRejectedValue(err), { ask, trust })).rejects.toBe(err);
    expect([ask.mock.calls.length, trust.mock.calls.length]).toEqual([0, 0]);
  });

  it("asks about a list that keeps changing three times and no more", async () => {
    let n = 0;
    const start = vi.fn(() => Promise.reject(refusal({ hash: `h${++n}` })));
    const ask = vi.fn().mockResolvedValue(true);
    const trust = vi.fn().mockResolvedValue(undefined);
    await expect(withRunTrust(start, { ask, trust })).rejects.toMatchObject({ cause: { params: { hash: "h4" } } });
    expect(trust.mock.calls).toEqual([["h1"], ["h2"], ["h3"]]);
    expect(ask).toHaveBeenCalledTimes(3);
  });
});

describe("decodeRunAsk", () => {
  it("keeps the one entry that may have no command", () => {
    const detected = [{ key: "verify.detected", command: "" }];
    expect(decodeRunAsk(params({ commands: JSON.stringify(detected) }))?.commands).toEqual(detected);
  });
});
